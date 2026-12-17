package admin

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"yesnas/internal/sys"
)

// Moving Docker to another folder with everything in it: images, containers and volumes.
//
// On the same file system the folders are renamed. Otherwise they are copied while the containers keep running, then the containers stop
// for a second, short copy of what changed. The old data is deleted only after Docker runs in the new folder and knows every container, image and volume.
// Until then any error puts everything back, also after a crash or power cut: what is going on is written to a file first.

// EngineProgress is how far the move is; Error is why the last one was undone.
type EngineProgress struct {
	Busy  bool     `json:"busy"`
	Root  string   `json:"root"`
	Step  string   `json:"step"`
	Pct   float64  `json:"pct"`
	Error string   `json:"error,omitempty"`
	Warn  []string `json:"warn,omitempty"` // moved, but these containers didn't start
}

type engineJob struct {
	Root    string    `json:"root"` // new folder; empty means the system default
	From    [2]string `json:"from"` // Docker's and containerd's data
	To      [2]string `json:"to"`
	Aside   [2]string `json:"aside"` // where data from an earlier time, found in the new place, is put; empty if there was none
	Rename  bool      `json:"rename"`
	Stopped bool      `json:"stopped"`
	Done    bool      `json:"done"` // Docker runs in the new folder; only cleaning up is left
	Up      []string  `json:"up"`   // containers that were running, in the order to start them
	Backup  []saved   `json:"backup"`
	// markers that are visible once the storage of the old and the new folder is mounted; empty for the system drive
	OldMark string `json:"oldMark"`
	NewMark string `json:"newMark"`
}

// EngineMover moves Docker's data. The functions are separate so that a test can use an engine of its own.
type EngineMover struct {
	files  engineFiles
	def    [2]string
	state  string
	stop   func(context.Context) error // after it Docker stays stopped, also when the computer restarts, until start
	start  func(context.Context) error
	docker func(context.Context, ...string) (string, error)

	mu  sync.Mutex
	now EngineProgress
}

func NewEngineMover(state string) *EngineMover {
	return &EngineMover{
		files: systemEngine, def: [2]string{"/var/lib/docker", "/var/lib/containerd"}, state: state,
		stop: func(ctx context.Context) error {
			if err := holdEngine(ctx); err != nil {
				return err
			}
			// the socket too, or the next request would start Docker again
			return sys.Run(ctx, "systemctl", "stop", "docker.socket", "docker.service", "containerd.service")
		},
		start: func(ctx context.Context) error {
			if err := releaseEngine(ctx); err != nil {
				return err
			}
			_ = sys.Run(ctx, "systemctl", "start", "docker.socket")
			return startEngine(ctx)
		},
		docker: func(ctx context.Context, args ...string) (string, error) {
			return dockerCLI(exec.CommandContext(ctx, "docker", args...))
		},
	}
}

// A half-moved folder looks empty to Docker and it would start over in it. These files keep it from starting, also after a power cut.
func holdFiles() (out []string) {
	for _, f := range engineUnits {
		out = append(out, filepath.Join(filepath.Dir(f), "yesnas-moving.conf"))
	}
	return out
}

func holdEngine(ctx context.Context) error {
	for _, f := range holdFiles() {
		if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(f, []byte("# YesNAS: the Docker data is being moved\n[Service]\nExecStartPre=/usr/bin/false\n"), 0o644); err != nil { // i18n:skip
			return err
		}
	}
	return sys.Run(ctx, "systemctl", "daemon-reload")
}

func releaseEngine(ctx context.Context) error {
	for _, f := range holdFiles() {
		if err := os.Remove(f); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	return sys.Run(ctx, "systemctl", "daemon-reload")
}

func dockerCLI(cmd *exec.Cmd) (string, error) {
	var fail bytes.Buffer
	cmd.Stderr = &fail
	out, err := cmd.Output()
	if err != nil {
		lines := strings.Split(strings.TrimSpace(fail.String()), "\n")
		return "", errors.New(strings.TrimPrefix(lines[len(lines)-1], "Error response from daemon: "))
	}
	return strings.TrimSpace(string(out)), nil
}

func (e *EngineMover) Progress() EngineProgress {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.now
}

func (e *EngineMover) Busy() bool { return e.Progress().Busy }

func (e *EngineMover) begin(root, step string) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.now.Busy {
		return false
	}
	e.now = EngineProgress{Busy: true, Root: root, Step: step}
	return true
}

func (e *EngineMover) step(text string, pct float64) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.now.Step, e.now.Pct = text, pct
}

func (e *EngineMover) end(warn []string, err error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.now.Busy, e.now.Warn = false, warn
	if err != nil {
		e.now.Error = err.Error()
	}
}

// Start checks the folder and moves in the background.
func (e *EngineMover) Start(ctx context.Context, root string) error {
	if !e.begin(root, "Checking the folders") {
		return errors.New("Docker's data is already being moved")
	}
	job, err := e.plan(ctx, root)
	if err != nil {
		e.end(nil, err)
		return err
	}
	go func() {
		warn, err := e.run(context.Background(), job)
		slog.Info("move docker", "from", job.From, "to", job.To, "rename", job.Rename, "warn", warn, "err", err)
		e.end(warn, err)
	}()
	return nil
}

// roots are Docker's and containerd's folders under root.
func (e *EngineMover) roots(root string) [2]string {
	if root == "" {
		return e.def
	}
	return [2]string{filepath.Join(root, "docker"), filepath.Join(root, "containerd")}
}

// current are the folders in use now, from their settings.
func (e *EngineMover) current() (out [2]string, err error) {
	out = e.def
	b, err := os.ReadFile(e.files.daemon)
	if err != nil && !os.IsNotExist(err) {
		return out, err
	}
	var d struct {
		Root string `json:"data-root"`
	}
	if len(bytes.TrimSpace(b)) > 0 {
		if err := json.Unmarshal(b, &d); err != nil {
			return out, errors.New(e.files.daemon + " isn't formatted correctly. Fix it first")
		}
	}
	if d.Root != "" {
		out[0] = filepath.Clean(d.Root)
	}
	if b, err = readContainerd(e.files.containerd); err != nil {
		return out, err
	}
	if r := containerdRoot(b); r != "" {
		out[1] = filepath.Clean(r)
	}
	return out, nil
}

var tomlRootValue = regexp.MustCompile(`^\s*root\s*=\s*["']([^"']+)["']`)

func containerdRoot(conf []byte) string {
	for l := range strings.Lines(string(conf)) {
		if strings.HasPrefix(strings.TrimSpace(l), "[") {
			break
		}
		if m := tomlRootValue.FindStringSubmatch(l); m != nil {
			return m[1]
		}
	}
	return ""
}

func inside(dir, path string) bool { return path == dir || strings.HasPrefix(path, dir+"/") }

func device(path string) (uint64, error) {
	var st syscall.Stat_t
	if err := syscall.Stat(path, &st); err != nil {
		return 0, errors.New("Couldn't find " + path)
	}
	return st.Dev, nil
}

func (e *EngineMover) plan(ctx context.Context, root string) (*engineJob, error) {
	if err := checkEngine(root); err != nil {
		return nil, err
	}
	if _, err := os.Stat(e.state); err == nil {
		return nil, errors.New("The last move was interrupted and isn't cleaned up yet. Try again in a minute.")
	}
	from, err := e.current()
	if err != nil {
		return nil, err
	}
	job := &engineJob{Root: root, From: from, To: e.roots(root), Rename: true}
	for i := range job.From {
		for _, to := range job.To {
			if inside(job.From[i], to) || inside(to, job.From[i]) {
				return nil, errors.New("Docker's data is already there")
			}
		}
		at := filepath.Dir(job.To[i])
		if root != "" {
			at = filepath.Dir(root)
		}
		a, err := device(job.From[i])
		if err != nil {
			return nil, err
		}
		b, err := device(at)
		if err != nil {
			return nil, err
		}
		up, err := device(filepath.Dir(job.From[i])) // a mount point can't be renamed
		if err != nil {
			return nil, err
		}
		if a != b || a != up {
			job.Rename = false
		}
		if list, err := os.ReadDir(job.To[i]); err == nil && len(list) > 0 {
			job.Aside[i] = job.To[i] + time.Now().Format(".old-20060102-150405")
		}
	}
	if err := e.movable(ctx, job); err != nil {
		return nil, err
	}
	if !job.Rename {
		var need uint64
		for _, d := range job.From {
			n, err := usage(ctx, d)
			if err != nil {
				return nil, err
			}
			need += n
		}
		var st syscall.Statfs_t
		at := filepath.Dir(job.To[0])
		if root != "" {
			at = filepath.Dir(root)
		}
		if err := syscall.Statfs(at, &st); err != nil {
			return nil, err
		}
		if free := st.Bavail * uint64(st.Bsize); need+need/20 > free {
			return nil, fmt.Errorf("Not enough space: needs %.1f GB, only %.1f GB left", float64(need+need/20)/1e9, float64(free)/1e9)
		}
	}
	job.Backup = e.files.backup()
	// folders that YesNAS chose before have the marker; the default ones are on the system drive
	if m := filepath.Join(filepath.Dir(job.From[0]), EngineMarker); exists(m) {
		job.OldMark = m
	}
	if root != "" {
		job.NewMark = filepath.Join(root, EngineMarker)
	}
	return job, nil
}

// movable refuses what would be lost or broken without any error.
func (e *EngineMover) movable(ctx context.Context, job *engineJob) error {
	driver, err := e.docker(ctx, "info", "-f", "{{.Driver}}")
	if err != nil {
		return err
	}
	if !job.Rename && !strings.HasPrefix(driver, "overlay") { // others keep images in subvolumes, which a copy leaves out
		return fmt.Errorf("Docker uses the storage driver %s, and its data can't be copied", driver)
	}
	ids, err := e.list(ctx, "ps", "-aq", "--no-trunc")
	if err != nil || len(ids) == 0 {
		return err
	}
	out, err := e.docker(ctx, append([]string{"inspect", "-f", `{{$n := .Name}}{{range .Mounts}}{{if eq .Type "bind"}}{{$n}}{{"\t"}}{{.Source}}{{"\n"}}{{end}}{{end}}`}, ids...)...)
	if err != nil {
		return err
	}
	for l := range strings.Lines(out) {
		name, src, ok := strings.Cut(strings.TrimSpace(l), "\t")
		if ok && slices.ContainsFunc(job.From[:], func(d string) bool { return inside(d, src) }) {
			return fmt.Errorf("%s uses %s, a folder inside Docker's own data, and wouldn't find it after moving", strings.TrimPrefix(name, "/"), src)
		}
	}
	return nil
}

func exists(path string) bool { _, err := os.Lstat(path); return err == nil }

// usage is the space dir takes, in bytes. Files that containers delete while it counts are no error.
func usage(ctx context.Context, dir string) (uint64, error) {
	out, _ := exec.CommandContext(ctx, "du", "-sxk", dir).Output()
	n, _, _ := strings.Cut(string(out), "\t")
	kb, err := strconv.ParseUint(n, 10, 64)
	if err != nil {
		return 0, errors.New("Couldn't read the size of " + dir)
	}
	return kb * 1024, nil
}

func (e *EngineMover) save(job *engineJob) error {
	b, err := json.Marshal(job)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(e.state), ".docker-move-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(b)
	if err = errors.Join(err, f.Sync(), f.Close()); err != nil {
		return err
	}
	return os.Rename(f.Name(), e.state)
}

func (e *EngineMover) run(ctx context.Context, job *engineJob) ([]string, error) {
	if job.Root != "" {
		if err := markEngine(job.Root); err != nil {
			return nil, err
		}
	}
	if err := e.save(job); err != nil {
		return nil, err
	}
	if err := e.move(ctx, job); err != nil {
		e.step("Putting everything back", 95)
		if undo := e.undo(ctx, job); undo != nil {
			return nil, fmt.Errorf("%w. Putting it back also failed: %w", err, undo)
		}
		return nil, err
	}
	return e.finish(ctx, job), nil
}

func (e *EngineMover) move(ctx context.Context, job *engineJob) error {
	for i, to := range job.Aside {
		if to != "" {
			if err := os.Rename(job.To[i], to); err != nil {
				return err
			}
		}
	}
	var since time.Time
	if !job.Rename {
		// after this, writing to a file always changes its time, even if a program keeps it mapped into memory
		since = time.Now().Add(-2 * time.Second)
		syscall.Sync()
		const text = "Copying. Apps keep running"
		e.step(text, 0)
		if err := e.copy(ctx, job, func(p float64) { e.step(text, p*0.85) }); err != nil {
			return err
		}
	}

	e.step("Stopping apps", 85)
	up, err := e.list(ctx, "ps", "-q", "--no-trunc")
	if err != nil {
		return err
	}
	job.Up, job.Stopped = up, true
	slices.Reverse(job.Up) // newest first in the list; a database usually was there before what uses it
	if err := e.save(job); err != nil {
		return err
	}
	for _, id := range up {
		_, _ = e.docker(ctx, "stop", id) // one that ended by itself is fine; what still runs shows below
	}
	if left, err := e.list(ctx, "ps", "-q", "--no-trunc"); err != nil || len(left) > 0 {
		return errors.Join(err, errors.New("Some containers couldn't be stopped"))
	}
	before, err := e.inventory(ctx)
	if err != nil {
		return err
	}
	if err := e.stop(ctx); err != nil {
		return err
	}
	for _, d := range job.From {
		if err := unmountIn(d); err != nil {
			return err
		}
	}

	if job.Rename {
		e.step("Moving. Apps are stopped", 88)
		for i := range job.From {
			if err := os.MkdirAll(filepath.Dir(job.To[i]), 0o755); err != nil {
				return err
			}
			if err := os.Rename(job.From[i], job.To[i]); err != nil {
				return err
			}
		}
	} else {
		const text = "Copying the last changes. Apps are stopped"
		e.step(text, 88)
		if err := e.copy(ctx, job, func(p float64) { e.step(text, 88+p*0.07) }); err != nil {
			return err
		}
		// a file changed right while it was being copied can have the same time and size in both; compare those by content
		for i := range job.From {
			if err := recheck(ctx, job.From[i], job.To[i], since); err != nil {
				return err
			}
		}
	}
	syscall.Sync()

	e.step("Starting Docker", 95)
	if err := e.files.set(ctx, job.Root); err != nil {
		return err
	}
	if err := e.start(ctx); err != nil {
		return fmt.Errorf("Docker couldn't start in the new folder, so it was switched back: %w", err)
	}
	after, err := e.inventory(ctx)
	if err != nil {
		return err
	}
	for _, x := range before {
		if !slices.Contains(after, x) {
			return errors.New("Docker didn't find everything in the new folder, so it was switched back")
		}
	}
	job.Done = true
	return e.save(job)
}

func (e *EngineMover) list(ctx context.Context, args ...string) ([]string, error) {
	out, err := e.docker(ctx, args...)
	return strings.Fields(out), err
}

// inventory is every container, image and volume Docker knows.
func (e *EngineMover) inventory(ctx context.Context) ([]string, error) {
	var all []string
	for _, args := range [][]string{{"ps", "-aq", "--no-trunc"}, {"images", "-aq", "--no-trunc"}, {"volume", "ls", "-q"}} {
		l, err := e.list(ctx, args...)
		if err != nil {
			return nil, err
		}
		all = append(all, l...)
	}
	return all, nil
}

func (e *EngineMover) copy(ctx context.Context, job *engineJob, show func(float64)) error {
	for i, from := range job.From {
		if err := os.MkdirAll(job.To[i], 0o710); err != nil {
			return err
		}
		if err := mirror(ctx, from, job.To[i], func(p float64) { show((float64(i)*100 + p) / 2) }); err != nil {
			return err
		}
	}
	return nil
}

func recheck(ctx context.Context, from, to string, since time.Time) error {
	list, err := exec.CommandContext(ctx, "find", from, "-xdev", "-type", "f", "-newermt", "@"+strconv.FormatInt(since.Unix(), 10), "-printf", `%P\0`).Output()
	if err != nil {
		return errors.New("Couldn't read " + from)
	}
	cmd := exec.CommandContext(ctx, "rsync", "-aHAXS", "--numeric-ids", "--checksum", "--from0", "--files-from=-", "--", from+"/", to+"/")
	cmd.Stdin = bytes.NewReader(list)
	if out, err := cmd.CombinedOutput(); err != nil {
		first, _, _ := strings.Cut(strings.TrimSpace(string(out)), "\n")
		return errors.New("Copying didn't finish: " + first)
	}
	return nil
}

var copied = regexp.MustCompile(`\s(\d+)%\s`)

// mirror makes to the same as from: owners, permissions, attributes, hard links and holes too. What is mounted inside is left out.
func mirror(ctx context.Context, from, to string, show func(float64)) error {
	cmd := exec.CommandContext(ctx, "rsync", "-aHAXSx", "--numeric-ids", "--delete", "--no-inc-recursive", "--info=progress2", "--", from+"/", to+"/")
	cmd.Env = append(os.Environ(), "LC_ALL=C.UTF-8")
	var fail bytes.Buffer
	cmd.Stderr = &fail
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return errors.New("rsync isn't installed")
	}
	lines := bufio.NewScanner(out)
	lines.Split(sys.SplitProgress)
	for lines.Scan() {
		if x := copied.FindStringSubmatch(lines.Text()); x != nil {
			p, _ := strconv.ParseFloat(x[1], 64)
			show(p)
		}
	}
	err = cmd.Wait()
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 24 { // files that went away while copying
		return nil
	}
	if err != nil {
		first, _, _ := strings.Cut(strings.TrimSpace(fail.String()), "\n")
		return errors.New("Copying didn't finish: " + first)
	}
	return nil
}

// unmountIn unmounts what stopped containers left mounted in dir. What is busy is an error: nothing may use the folder now.
// So is anything Docker didn't mount, such as a drive for one volume: it would be left out.
func unmountIn(dir string) error {
	b, err := os.ReadFile("/proc/self/mountinfo")
	if err != nil {
		return err
	}
	var at []string
	for l := range strings.Lines(string(b)) {
		if f := strings.Fields(l); len(f) > 4 {
			p := strings.ReplaceAll(f[4], `\040`, " ")
			if p == dir || !inside(dir, p) {
				continue
			}
			if i := slices.Index(f, "-"); i < 0 || i+1 >= len(f) || !slices.Contains([]string{"overlay", "tmpfs", "nsfs"}, f[i+1]) {
				return errors.New("Other storage is mounted at " + p)
			}
			at = append(at, p)
		}
	}
	slices.Reverse(at)
	for _, p := range at {
		if err := syscall.Unmount(p, 0); err != nil {
			return fmt.Errorf("%s is still in use", p)
		}
	}
	return nil
}

// empty deletes a data folder. A mount point stays, empty.
func empty(dir string) error {
	if err := unmountIn(dir); err != nil {
		return err
	}
	list, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return nil
	}
	for _, x := range list {
		err = errors.Join(err, os.RemoveAll(filepath.Join(dir, x.Name())))
	}
	_ = os.Remove(dir)
	return err
}

// leave removes the marker of a folder Docker no longer uses.
func leave(dockerDir string) {
	root := filepath.Dir(dockerDir)
	if m := filepath.Join(root, EngineMarker); exists(m) && !exists(dockerDir) {
		_ = os.Remove(m)
		_ = os.Remove(root)
	}
}

// undo goes back to the old folders. It can be repeated, so a crash in the middle of it does no harm.
func (e *EngineMover) undo(ctx context.Context, job *engineJob) error {
	if job.Stopped {
		// Docker may have started in the new folder, and with it containers that always start
		soon, cancel := context.WithTimeout(ctx, 2*time.Minute)
		up, _ := e.list(soon, "ps", "-q", "--no-trunc")
		for _, id := range up {
			_, _ = e.docker(soon, "stop", id)
		}
		cancel()
		if err := e.stop(ctx); err != nil {
			return err
		}
	}
	for i := range job.To {
		if job.Aside[i] != "" && !exists(job.Aside[i]) {
			continue // it stopped before this folder was touched: what is in it is the data from before
		}
		if job.Rename {
			if list, _ := os.ReadDir(job.To[i]); len(list) > 0 { // it was empty, so this is the data
				if list, _ := os.ReadDir(job.From[i]); len(list) > 0 {
					return fmt.Errorf("Docker data is in both %s and %s", job.From[i], job.To[i])
				}
				_ = os.Remove(job.From[i])
				if err := unmountIn(job.To[i]); err != nil {
					return err
				}
				if err := os.Rename(job.To[i], job.From[i]); err != nil {
					return err
				}
			}
			_ = os.Remove(job.To[i])
		} else if err := empty(job.To[i]); err != nil {
			slog.Warn("delete half moved docker data", "dir", job.To[i], "err", err)
		}
		if job.Aside[i] != "" {
			_ = os.Rename(job.Aside[i], job.To[i])
		}
	}
	for _, b := range job.Backup {
		b.restore()
	}
	syscall.Sync()
	if job.Stopped {
		if err := e.start(ctx); err != nil {
			return err
		}
		if warn := e.startAll(ctx, job.Up); len(warn) > 0 {
			slog.Warn("start after undoing the docker move", "err", warn)
		}
	}
	err := os.Remove(e.state)
	if job.Root != "" {
		leave(job.To[0])
	}
	return err
}

// finish starts the containers and deletes the old data.
func (e *EngineMover) finish(ctx context.Context, job *engineJob) []string {
	e.step("Starting apps", 97)
	warn := e.startAll(ctx, job.Up)
	switch {
	case job.Rename:
	case len(warn) > 0: // maybe something is wrong with the copy after all
		warn = append(warn, fmt.Sprintf("The old data is still in %s and %s", job.From[0], job.From[1]))
	default:
		e.step("Deleting the old copy", 99)
		for _, d := range job.From {
			if err := empty(d); err != nil {
				slog.Warn("delete old docker data", "dir", d, "err", err)
				warn = append(warn, "Couldn't delete "+d)
			}
		}
	}
	for _, d := range job.Aside {
		if d != "" {
			warn = append(warn, "Docker data from before is now in "+d)
		}
	}
	if err := os.Remove(e.state); err != nil {
		slog.Warn("docker move", "err", err)
	}
	if job.From != e.def {
		leave(job.From[0])
	}
	return warn
}

func (e *EngineMover) startAll(ctx context.Context, ids []string) (warn []string) {
	for _, id := range ids {
		if _, err := e.docker(ctx, "start", id); err != nil {
			name, _ := e.docker(ctx, "inspect", "-f", "{{.Name}}", id)
			if name = strings.TrimPrefix(name, "/"); name == "" {
				continue // gone: it was set to be deleted when it stops
			}
			warn = append(warn, name+": "+err.Error())
		}
	}
	return warn
}

// Recover completes or undoes a move that was interrupted. It is busy from the start, and goes on in the background:
// storage may be mounted later than this program starts.
func (e *EngineMover) Recover(ctx context.Context) {
	b, err := os.ReadFile(e.state)
	if err != nil {
		return
	}
	var job engineJob
	if err := json.Unmarshal(b, &job); err != nil {
		slog.Error("docker move", "err", err)
		return
	}
	if e.begin(job.Root, "Waiting for the storage") {
		go e.resume(ctx, &job)
	}
}

func (e *EngineMover) resume(ctx context.Context, job *engineJob) {
	since := time.Now()
	for {
		var wait bool
		switch {
		case job.Done: // the old data is only to be deleted; don't wait forever for a drive that is gone
			wait = (missing(job.OldMark) || missing(job.NewMark)) && time.Since(since) < 10*time.Minute
		case job.Rename:
			wait = missing(job.OldMark) && missing(job.NewMark)
		default: // the old data is complete and the copy isn't needed
			wait = missing(job.OldMark)
		}
		if !wait {
			break
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(3 * time.Second):
		}
	}
	ctx = context.WithoutCancel(ctx)
	if job.Done {
		if err := e.start(ctx); err != nil {
			slog.Warn("start docker", "err", err)
		}
		e.end(e.finish(ctx, job), nil)
		return
	}
	e.step("Putting everything back", 95)
	err := errors.New("The move was interrupted, so Docker was switched back to the old folder")
	if undo := e.undo(ctx, job); undo != nil {
		err = fmt.Errorf("The move was interrupted. Putting it back also failed: %w", undo)
	}
	slog.Warn("docker move", "err", err)
	e.end(nil, err)
}

func missing(mark string) bool { return mark != "" && !exists(mark) }

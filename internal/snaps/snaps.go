// Package snaps manages snapshots of Btrfs storage pools.
//
// Manager runs in the root component; Service is on the web side and only forwards requests.
// Snapshots are kept in the storage pool's .snapshots/<time>; name, lock and schedule are written in the adjacent meta.json, so they survive moving the drives to another machine.
package snaps

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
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

	"yesnas/internal/storage"
	"yesnas/internal/sys"
)

const (
	Folder = ".snapshots"
	// Stamp is the name of the snapshot folder, in the server's time zone; Samba's "Previous Versions" reads the same format.
	Stamp = "2006-01-02_15-04-05"
)

type Snap struct {
	ID     string `json:"id"` // folder name
	Name   string `json:"name"`
	T      int64  `json:"t"`
	Size   int64  `json:"size"`            // space used only by this snapshot, -1 if not counted yet
	Total  *int64 `json:"total,omitempty"` // total content inside, empty if not counted yet
	Auto   bool   `json:"auto"`
	Locked bool   `json:"locked"`
}

type Policy struct {
	On      bool   `json:"on"`
	Every   string `json:"every"`   // hour day week
	At      string `json:"at"`      // 03:00
	Weekday int    `json:"weekday"` // day of the week for weekly, 1–7, 7 is Sunday; 0 is from older saves and means Monday
	Keep    int    `json:"keep"`    // days
	PreSnap bool   `json:"preSnap"`
	Browse  bool   `json:"browse"`
}

type meta struct {
	Policy  Policy `json:"policy"`
	Checked int64  `json:"checked"` // when the schedule was last checked; ones missed while powered off are made up
	Snaps   []Snap `json:"snaps"`   // newest first
	Pending bool   `json:"pending"` // being restored; still true after a power loss, meaning it was only half done
}

// Pool is the snapshots of one storage pool; when Busy is not empty it is restoring or cloning.
type Pool struct {
	Policy Policy  `json:"policy"`
	Snaps  []Snap  `json:"snaps"`
	Busy   string  `json:"busy"`
	Pct    float64 `json:"pct"`
	Next   int64   `json:"next"`  // next automatic snapshot, milliseconds; 0 if off
	Error  string  `json:"error"` // reason the latest schedule or restore failed
}

type Request struct {
	Pool    string   `json:"pool"`
	IDs     []string `json:"ids"`
	Name    string   `json:"name"`
	Locked  bool     `json:"locked"`
	Policy  *Policy  `json:"policy"`
	Kind    string   `json:"kind"` // dirs clone pool
	Dirs    []string `json:"dirs"` // relative paths in the storage pool
	PreSnap bool     `json:"preSnap"`
	Drop    []string `json:"drop"` // for per-file restore: when the nth of Dirs is restored, delete the nth here (empty means do not delete), relative paths in the storage pool
}

type Reply struct {
	Pools map[string]Pool `json:"pools"`
	Dirs  []string        `json:"dirs,omitempty"`
	Empty []string        `json:"empty,omitempty"` // those in Dirs with no visible content
	Files *int            `json:"files,omitempty"` // number of files at the top level; older components lack this, and cannot restore them either
}

type job struct {
	what string
	pct  float64
	done bool
}

type Manager struct {
	// Changed is called after the browse setting changes, so shares regenerate the configuration.
	Changed func(context.Context)

	mu     sync.Mutex
	jobs   map[string]*job
	errs   map[string]string
	paused map[string]bool
	du     struct { // storage pool whose size is being counted
		pool string
		stop context.CancelFunc
		done chan struct{}
	}
}

func New() *Manager {
	return &Manager{jobs: map[string]*job{}, errs: map[string]string{}, paused: map[string]bool{}}
}

var defaults = Policy{Every: "day", At: "03:00", Keep: 30, PreSnap: true}

/* -- read and write -- */

// btrfs lists the mounted Btrfs storage pools: ID → directory.
func btrfs(ctx context.Context) (map[string]string, error) {
	all, err := storage.Mounted(ctx)
	if err != nil {
		return nil, err
	}
	maps.DeleteFunc(all, func(_, dir string) bool {
		var st syscall.Statfs_t
		return syscall.Statfs(dir, &st) != nil || st.Type != 0x9123683e
	})
	return all, nil
}

// folder is the snapshot folder. The storage pool root belongs to a normal user, so confirm it is a real folder created by root.
func folder(root string, create bool) (string, error) {
	dir := filepath.Join(root, Folder)
	if create {
		if err := os.Mkdir(dir, 0o700); err != nil && !errors.Is(err, os.ErrExist) {
			return "", err
		}
	}
	i, err := os.Lstat(dir)
	if err != nil {
		return "", err
	}
	if !i.IsDir() || i.Sys().(*syscall.Stat_t).Uid != uint32(os.Geteuid()) {
		return "", errors.New(dir + " is being used by another program")
	}
	return dir, nil
}

func load(root string) (meta, error) {
	m := meta{Policy: defaults, Snaps: []Snap{}}
	dir, err := folder(root, false)
	if errors.Is(err, os.ErrNotExist) {
		return m, nil
	}
	if err != nil {
		return m, err
	}
	b, err := os.ReadFile(filepath.Join(dir, "meta.json"))
	if errors.Is(err, os.ErrNotExist) {
		return m, nil
	}
	if err == nil {
		err = json.Unmarshal(b, &m)
	}
	if err != nil {
		return m, fmt.Errorf("Couldn't read the snapshot records: %w", err)
	}
	m.Snaps = slices.DeleteFunc(m.Snaps, func(s Snap) bool {
		_, err := os.Lstat(filepath.Join(dir, s.ID))
		return errors.Is(err, os.ErrNotExist)
	})
	return m, nil
}

func save(root string, m meta) error {
	dir, err := folder(root, true)
	if err != nil {
		return err
	}
	mode := os.FileMode(0o700)
	if m.Policy.Browse {
		mode = 0o755
	}
	if err := os.Chmod(dir, mode); err != nil {
		return err
	}
	b, err := json.Marshal(m)
	if err != nil {
		return err
	}
	p := filepath.Join(dir, "meta.json")
	if err := os.WriteFile(p+".new", b, 0o600); err != nil {
		return err
	}
	return os.Rename(p+".new", p)
}

/* -- operations -- */

func (m *Manager) Do(ctx context.Context, action string, r Request) (Reply, error) {
	pools, err := btrfs(ctx)
	if err != nil {
		return Reply{}, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	out := Reply{}
	if action != "list" {
		root := pools[r.Pool]
		if root == "" {
			return out, errors.New("The pool isn't mounted or doesn't support snapshots")
		}
		if j := m.jobs[r.Pool]; action != "dirs" && (j != nil && !j.done || m.paused[r.Pool]) {
			return out, errors.New("The pool is busy with another operation. Wait for it to finish.")
		}
		d, err := load(root)
		if err != nil {
			return out, err
		}
		browse := d.Policy.Browse
		if action == "dirs" {
			if out.Dirs, out.Empty, err = dirs(root, d, r.IDs); err == nil {
				var f []string
				f, err = loose(filepath.Join(root, Folder, r.IDs[0]))
				n := len(f)
				out.Files = &n
			}
		} else {
			err = m.change(ctx, action, root, &d, r)
		}
		if err != nil {
			return out, err
		}
		if browse != d.Policy.Browse && m.Changed != nil {
			m.Changed(ctx)
		}
	}
	out.Pools = map[string]Pool{}
	for id, root := range pools {
		d, err := load(root)
		p := Pool{Policy: d.Policy, Snaps: d.Snaps, Error: m.errs[id]}
		if err != nil {
			p.Error = err.Error()
		}
		if d.Policy.On && clock.MatchString(d.Policy.At) {
			p.Next = next(d.Policy, sys.Now()).UnixMilli()
		}
		if j := m.jobs[id]; j != nil && !j.done {
			p.Busy, p.Pct = j.what, j.pct
		} else if d.Pending && p.Error == "" {
			p.Error = "The last restore didn't finish. Restore again."
		}
		out.Pools[id] = p
	}
	return out, nil
}

func (m *Manager) change(ctx context.Context, action, root string, d *meta, r Request) error {
	at := func(id string) int { return slices.IndexFunc(d.Snaps, func(s Snap) bool { return s.ID == id }) }
	for _, id := range r.IDs {
		if at(id) < 0 {
			return errors.New("Snapshot not found. Refresh the page.")
		}
	}
	name := strings.TrimSpace(r.Name)
	if len([]rune(name)) > 60 {
		return errors.New("Names can be up to 60 characters")
	}
	switch action {
	case "create":
		if name == "" {
			n := 1
			for _, s := range d.Snaps {
				if !s.Auto {
					n++
				}
			}
			name = "Manual snapshot " + strconv.Itoa(n)
		}
		return take(ctx, root, d, Snap{Name: name, Locked: r.Locked})
	case "lock":
		for _, id := range r.IDs {
			d.Snaps[at(id)].Locked = r.Locked
		}
		return save(root, *d)
	case "delete":
		for _, id := range r.IDs {
			if d.Snaps[at(id)].Locked {
				return errors.New("Unlock a locked snapshot before deleting it")
			}
		}
		m.halt(r.Pool)
		return drop(ctx, root, d, r.IDs)
	case "policy":
		p := r.Policy
		if p == nil || !slices.Contains([]string{"hour", "day", "week"}, p.Every) || !clock.MatchString(p.At) || p.Keep < 1 || p.Keep > 3650 || p.Weekday < 0 || p.Weekday > 7 {
			return errors.New("Invalid settings")
		}
		if p.On && !d.Policy.On || p.Every != d.Policy.Every || p.At != d.Policy.At || p.Weekday != d.Policy.Weekday {
			d.Checked = time.Now().UnixMilli() // starting from the next one
		}
		d.Policy = *p
		delete(m.errs, r.Pool)
		return save(root, *d)
	case "restore":
		if len(r.IDs) != 1 {
			return errors.New("Choose a snapshot")
		}
		return m.restore(ctx, root, d, d.Snaps[at(r.IDs[0])], r)
	}
	return errors.New("Unknown action")
}

func take(ctx context.Context, root string, d *meta, s Snap) error {
	dir, err := folder(root, true)
	if err != nil {
		return err
	}
	now := time.Now()
	for s.ID = now.Format(Stamp); ; s.ID = now.Format(Stamp) {
		if _, err := os.Lstat(filepath.Join(dir, s.ID)); errors.Is(err, os.ErrNotExist) {
			break
		}
		now = now.Add(time.Second)
	}
	if err := sys.Run(ctx, "btrfs", "subvolume", "snapshot", "-r", root, filepath.Join(dir, s.ID)); err != nil {
		return err
	}
	s.T, s.Size = now.UnixMilli(), -1
	d.Snaps = append([]Snap{s}, d.Snaps...)
	return save(root, *d)
}

func drop(ctx context.Context, root string, d *meta, ids []string) error {
	dir, err := folder(root, false)
	if err != nil {
		return err
	}
	for _, id := range ids {
		if _, err := time.Parse(Stamp, id); err != nil {
			return errors.New("Invalid snapshot name")
		}
		if err = sys.Run(ctx, "btrfs", "subvolume", "delete", filepath.Join(dir, id)); err != nil {
			return errors.Join(err, save(root, *d))
		}
		i := slices.IndexFunc(d.Snaps, func(s Snap) bool { return s.ID == id })
		d.Snaps = slices.Delete(d.Snaps, i, i+1)
		// data it shared with the removed one may now be used only by its neighbors
		for _, n := range []int{i - 1, i} {
			if n >= 0 && n < len(d.Snaps) {
				d.Snaps[n].Size = -1
			}
		}
	}
	return save(root, *d)
}

// dirs lists the first-level folders in a snapshot; ones deleted since can be found again.
func dirs(root string, d meta, ids []string) (out, empty []string, err error) {
	if len(ids) != 1 || !slices.ContainsFunc(d.Snaps, func(s Snap) bool { return s.ID == ids[0] }) {
		return nil, nil, errors.New("Snapshot not found. Refresh the page.")
	}
	at := filepath.Join(root, Folder, ids[0])
	list, err := os.ReadDir(at)
	out = []string{}
	for _, e := range list {
		if e.IsDir() && !strings.HasPrefix(e.Name(), ".") && e.Name() != "lost+found" {
			out = append(out, e.Name())
			if blank(filepath.Join(at, e.Name())) {
				empty = append(empty, e.Name())
			}
		}
	}
	return out, empty, err
}

// blank says the folder holds only hidden files, such as unfinished uploads, and looks empty in file management.
func blank(dir string) bool {
	f, err := os.Open(dir)
	if err != nil {
		return false
	}
	defer f.Close()
	for {
		names, err := f.Readdirnames(100)
		if slices.ContainsFunc(names, func(n string) bool { return !strings.HasPrefix(n, ".") }) {
			return false
		}
		if err != nil {
			return errors.Is(err, io.EOF)
		}
	}
}

/* -- schedule -- */

var clock = regexp.MustCompile(`^([01]\d|2[0-3]):[0-5]\d$`)

// previous is the last time the schedule should have run.
func previous(p Policy, now time.Time) time.Time {
	if p.Every == "hour" {
		// do not use Truncate: it rounds by UTC and would land on the half hour in time zones like +5:30
		return time.Date(now.Year(), now.Month(), now.Day(), now.Hour(), 0, 0, 0, now.Location())
	}
	h, _ := strconv.Atoi(p.At[:2])
	min, _ := strconv.Atoi(p.At[3:])
	day := time.Weekday(max(p.Weekday, 1) % 7)
	for back := 0; ; back++ {
		t := time.Date(now.Year(), now.Month(), now.Day()-back, h, min, 0, 0, now.Location())
		if !t.After(now) && (p.Every != "week" || t.Weekday() == day) {
			return t
		}
	}
}

func next(p Policy, now time.Time) time.Time {
	switch p.Every {
	case "hour":
		return previous(p, now.Add(time.Hour))
	case "week":
		return previous(p, now.AddDate(0, 0, 7))
	}
	return previous(p, now.AddDate(0, 0, 1))
}

// expired is the automatic snapshots past their time; locked and manual ones are kept forever.
func expired(d meta, now time.Time) (ids []string) {
	// the newest automatic snapshot is always kept: when the clock jumps forward (dead motherboard battery, time sync error) not everything is deleted at once
	newest := int64(0)
	for _, s := range d.Snaps {
		if s.Auto {
			newest = max(newest, s.T)
		}
	}
	for _, s := range d.Snaps {
		if s.Auto && !s.Locked && s.T != newest && now.Sub(time.UnixMilli(s.T)) > time.Duration(d.Policy.Keep)*24*time.Hour {
			ids = append(ids, s.ID)
		}
	}
	return ids
}

func (m *Manager) Run(ctx context.Context) {
	for {
		m.tick(ctx, sys.Now())
		select {
		case <-ctx.Done():
			return
		case <-time.After(30 * time.Second):
		}
	}
}

func (m *Manager) tick(ctx context.Context, now time.Time) {
	pools, err := btrfs(ctx)
	if err != nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for id, root := range pools {
		if j := m.jobs[id]; j != nil && !j.done || m.paused[id] {
			continue
		}
		d, err := load(root)
		if err != nil {
			continue
		}
		if d.Checked > now.UnixMilli() { // the clock was set back: otherwise it would wait until the original time to take the next one
			d.Checked = now.UnixMilli()
		}
		if d.Policy.On && clock.MatchString(d.Policy.At) && previous(d.Policy, now).UnixMilli() > d.Checked {
			d.Checked = now.UnixMilli()
			if err = take(ctx, root, &d, Snap{Name: "Automatic snapshot of " + now.Format("01-02 15:04"), Auto: true}); err != nil {
				err = errors.Join(err, save(root, d)) // try again next time, without repeating every half minute
			}
		}
		if old := expired(d, now); err == nil && len(old) > 0 {
			m.halt(id)
			err = drop(ctx, root, &d, old)
		}
		if err != nil {
			slog.Error("snapshot", "pool", root, "err", err)
			m.errs[id] = "Automatic snapshot failed: " + err.Error()
		} else if strings.HasPrefix(m.errs[id], "Automatic snapshot") && d.Checked == now.UnixMilli() {
			delete(m.errs, id)
		}
		m.measure(ctx, id, root, d)
	}
}

// measure counts the content and exclusive space of one snapshot in the background, one at a time. The newest still shares data with the current data; its exclusive space is counted once the next one exists.
func (m *Manager) measure(ctx context.Context, id, root string, d meta) {
	if m.du.pool != "" {
		return
	}
	i := pending(d.Snaps)
	if i < 0 {
		return
	}
	snap, newest := d.Snaps[i].ID, i == 0
	ctx, stop := context.WithTimeout(ctx, 3*time.Hour)
	done := make(chan struct{})
	m.du.pool, m.du.stop, m.du.done = id, stop, done
	go func() {
		out, err := exec.CommandContext(ctx, "nice", "-n19", "ionice", "-c3", "btrfs", "filesystem", "du", "-s", "--raw", filepath.Join(root, Folder, snap)).Output()
		halted := ctx.Err() != nil
		stop()
		close(done)
		m.mu.Lock()
		defer m.mu.Unlock()
		if m.du.done == done {
			m.du.pool = ""
		}
		if halted || m.paused[id] {
			return
		}
		total, own := int64(0), int64(0)
		if err == nil {
			total, own, err = usage(string(out))
		}
		if err != nil {
			slog.Warn("snapshot size", "err", err)
		}
		if d, err := load(root); err == nil {
			if i := slices.IndexFunc(d.Snaps, func(s Snap) bool { return s.ID == snap }); i >= 0 {
				d.Snaps[i].Total = &total
				if !newest {
					d.Snaps[i].Size = own
				}
				_ = save(root, d)
			}
		}
	}()
}

// pending is the next snapshot to count, -1 if none.
func pending(list []Snap) int {
	for i, s := range list {
		if s.Total == nil || i > 0 && s.Size < 0 {
			return i
		}
	}
	return -1
}

// usage takes the first two columns of btrfs filesystem du: total and exclusive.
func usage(out string) (total, own int64, err error) {
	lines := strings.Split(strings.TrimSpace(out), "\n")
	f := strings.Fields(lines[len(lines)-1])
	if len(f) < 3 {
		return 0, 0, errors.New("unexpected output: " + out)
	}
	if total, err = strconv.ParseInt(f[0], 10, 64); err == nil {
		own, err = strconv.ParseInt(f[1], 10, 64)
	}
	return total, own, err
}

// halt stops counting for this storage pool, since it keeps the drives busy; mu must be taken first.
func (m *Manager) halt(pool string) {
	if m.du.pool == pool && pool != "" {
		m.du.stop()
		<-m.du.done
		m.du.pool = ""
	}
}

// Pause stops background work before a storage pool is unmounted; refused while restoring. Call Resume afterwards.
func (m *Manager) Pause(pool string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if j := m.jobs[pool]; j != nil && !j.done {
		return fmt.Errorf("%s in progress. Wait for it to finish.", j.what)
	}
	m.paused[pool] = true
	m.halt(pool)
	return nil
}

func (m *Manager) Resume(pool string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.paused, pool)
}

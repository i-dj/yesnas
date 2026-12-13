package netfs

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"yesnas/internal/i18n"
)

const (
	maxDirs  = 2000
	maxFiles = 300
)

// browse lists the folders and files on the server, for choosing when filling in; when the path is empty, it lists shares, export paths or buckets.
func (m *Manager) browse(ctx context.Context, x *saved) (Reply, error) {
	ctx, cancel := context.WithTimeout(ctx, patience)
	defer cancel()
	dir, err := os.MkdirTemp("", "yesnas-net-")
	if err != nil {
		return Reply{}, err
	}
	defer os.Remove(dir)
	var list, files []string
	switch {
	case x.Kind == "smb" && x.Path == "":
		list, err = x.shares(ctx)
	case x.kernel():
		if x.Kind == "nfs" && x.Path == "/" {
			out, _ := exec.CommandContext(ctx, "showmount", "-e", "--no-headers", x.Host).Output()
			if list = parseExports(string(out)); len(list) > 0 {
				break
			}
		}
		list, files, err = m.look(ctx, x, dir) // servers with only NFSv4 can also be seen this way
	default:
		list, files, err = x.remoteDirs(ctx, dir)
	}
	if err != nil {
		return Reply{}, err
	}
	slices.Sort(list)
	slices.Sort(files)
	list = slices.Compact(list)
	// hidden files go last, so the limit leaves out those first
	slices.SortStableFunc(files, func(a, b string) int { return cmpBool(hidden(a), hidden(b)) })
	n := min(len(files), maxFiles)
	out := Reply{Dirs: list[:min(len(list), maxDirs)], Files: files[:n], More: len(files) - n, Hidden: []string{}}
	for _, x := range append(slices.Clone(out.Dirs), out.Files...) {
		if hidden(x) {
			out.Hidden = append(out.Hidden, x)
		}
	}
	return out, nil
}

// hidden says whether the picker leaves a name out unless asked: dot names and the ransomware decoys YesNAS puts in its shares.
func hidden(name string) bool {
	return strings.HasPrefix(name, ".") || slices.Contains(i18n.DecoyNames, name)
}

func cmpBool(a, b bool) int {
	switch {
	case a == b:
		return 0
	case a:
		return 1
	}
	return -1
}

func (x *saved) shares(ctx context.Context) ([]string, error) {
	args := []string{"-L", x.Host, "-g"}
	user, domain := x.account()
	if user == "" {
		args = append(args, "-N")
	} else {
		args = append(args, "-A", "/dev/stdin") // the password does not appear on the command line
	}
	cmd := exec.CommandContext(ctx, "smbclient", args...)
	if user != "" {
		text := "username=" + user + "\npassword=" + x.Pass + "\n"
		if domain != "" {
			text += "domain=" + domain + "\n"
		}
		cmd.Stdin = strings.NewReader(text)
	}
	out, err := cmd.CombinedOutput()
	if errors.Is(err, exec.ErrNotFound) {
		return nil, errors.New("smbclient isn't installed. Run the helper install command again.")
	}
	if ctx.Err() != nil {
		return nil, errors.New("The server isn't responding")
	}
	if list := parseShares(string(out)); err == nil || len(list) > 0 {
		return list, nil
	}
	slog.Warn("smbclient", "host", x.Host, "out", string(out))
	return nil, reason(string(out))
}

// parseShares keeps only file shares, not printers or admin shares ending in $.
func parseShares(out string) []string {
	list := []string{}
	for l := range strings.Lines(out) {
		if f := strings.Split(l, "|"); len(f) > 2 && f[0] == "Disk" && !strings.HasSuffix(f[1], "$") {
			list = append(list, f[1])
		}
	}
	return list
}

// each line of parseExports is "path allowed-address"; the path may contain spaces, the address does not.
func parseExports(out string) []string {
	list := []string{}
	for l := range strings.Lines(out) {
		l = strings.TrimSpace(l)
		if i := strings.LastIndexAny(l, " \t"); i > 0 {
			l = strings.TrimSpace(l[:i])
		}
		if l = strings.Trim(l, "/"); l != "" {
			list = append(list, l)
		}
	}
	return list
}

// look mounts temporarily read-only to see what is inside.
func (m *Manager) look(ctx context.Context, x *saved, dir string) (dirs, files []string, err error) {
	if err := m.kernelMount(ctx, x, dir, true); err != nil {
		return nil, nil, err
	}
	defer exec.Command("umount", "-l", dir).Run()
	items, err := os.ReadDir(dir)
	if err != nil {
		return nil, nil, errors.New("No permission to view this folder")
	}
	for _, e := range items {
		switch {
		case e.IsDir():
			dirs = append(dirs, e.Name())
		case e.Type().IsRegular():
			files = append(files, e.Name())
		}
	}
	return dirs, files, nil
}

func (x *saved) remoteDirs(ctx context.Context, dir string) (dirs, files []string, err error) {
	key := filepath.Join(dir, "key")
	defer os.Remove(key)
	text, err := x.config(ctx, key)
	if err != nil {
		return nil, nil, err
	}
	conf := filepath.Join(dir, "conf")
	defer os.Remove(conf)
	if err := os.WriteFile(conf, []byte(text), 0o600); err != nil {
		return nil, nil, err
	}
	var fail bytes.Buffer
	cmd := exec.CommandContext(ctx, "rclone", "lsf", x.remote(), "--config", conf, "--max-depth", "1", "--contimeout", "8s", "--timeout", "12s", "--retries", "1", "--low-level-retries", "1")
	cmd.Stderr = &fail
	out, err := cmd.Output()
	if ctx.Err() != nil {
		return nil, nil, errors.New("The server isn't responding")
	}
	if err != nil {
		slog.Warn("rclone", "kind", x.Kind, "host", x.Host, "out", fail.String())
		return nil, nil, x.failed(fail.String())
	}
	dirs, files = parseList(string(out))
	return dirs, files, nil
}

// parseList reads the result of rclone lsf: one per line, folders end with /.
func parseList(out string) (dirs, files []string) {
	for l := range strings.Lines(out) {
		l = strings.TrimRight(l, "\r\n")
		name, folder := strings.CutSuffix(l, "/")
		switch {
		case name == "" || name == "." || name == "..":
		case folder:
			dirs = append(dirs, name)
		default:
			files = append(files, name)
		}
	}
	return dirs, files
}

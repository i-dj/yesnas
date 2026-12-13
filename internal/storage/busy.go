package storage

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// these operations require unmounting the storage pool first
var unmounts = []string{"format", "delete", "unmount", "eject"}

// op names an operation in the log: on its own, with its object, and as the verb in "turn it off first, then …"
type op struct{ name, with, verb string }

var ops = map[string]op{
	"mount":   {"Mount pool", "Mount %s", "mount it"},
	"unmount": {"Unmount pool", "Unmount %s", "unmount it"},
	"eject":   {"Eject external drive", "Eject %s", "eject it"},
	"rename":  {"Rename pool", "Rename %s", "rename it"},
	"create":  {"Create pool", "Create pool %s", "create it"},
	"format":  {"Format pool", "Format %s", "format it"},
	"delete":  {"Delete pool", "Delete %s", "delete it"},
	"expand":  {"Expand pool", "Expand %s", "expand it"},
	"replace": {"Replace drive", "Replace a drive in %s", "replace the drive"},
	"spare":   {"Set hot spare", "Set a hot spare for %s", "set the hot spare"},
	"unspare": {"Remove hot spare", "Remove the hot spare from %s", "remove the hot spare"},
	"scrub":   {"Scrub pool", "Scrub pool %s", "scrub it"},
	"bench":   {"Test pool speed", "Test speed of %s", "test its speed"},
	"key":     {"Back up key", "Back up the key for %s", "back up the key"},
	"test":    {"Test drive", "Test drive %s", "test it"},
	"wipe":    {"Erase drive", "Erase drive %s", "erase it"},
	"locate":  {"Locate drive", "Locate drive %s", "locate it"},
	"system":  {"Keep system", "Keep the system on %s", "keep the system there"},
}

// opWhat is the operation on name, e.g. "Format Pool-1"
func opWhat(action, name string) string {
	o := ops[action]
	if name == "" {
		return o.name
	}
	return fmt.Sprintf(o.with, name)
}

// what is the "what was done" in the log, e.g. "Format Pool-1"
func (s *Service) what(action string, r request) string { return opWhat(action, s.target(r)) }

// target is the name of the pool or drive the request is about
func (s *Service) target(r request) string {
	name := r.Name
	if l := s.layout.Load(); l != nil {
		for _, p := range l.Pools {
			if p.ID == r.Pool {
				name = p.Name
			}
		}
		if name == "" && len(r.Disks) > 0 {
			name = l.bay(r.Disks[0])
		}
	}
	return name
}

// inUse finds who is using this storage pool: VMs, containers, other processes started by this program. It cannot find everything (root's processes are invisible); it only blocks first and explains clearly.
func (s *Service) inUse(ctx context.Context, action string, r request) error {
	if !slices.Contains(unmounts, action) {
		return nil
	}
	l := s.layout.Load()
	if l == nil {
		return nil
	}
	var p *Pool
	for i := range l.Pools {
		if l.Pools[i].ID == r.Pool {
			p = &l.Pools[i]
		}
	}
	if p == nil || p.Mount == "" {
		return nil
	}
	vms, apps := users(p.Mount)
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	boxes := containersOn(ctx, p.Mount)
	var parts []string
	if len(vms) > 0 {
		parts = append(parts, "VM "+strings.Join(vms, ", "))
	}
	if len(boxes) > 0 {
		parts = append(parts, "Container "+strings.Join(boxes, ", "))
	}
	if len(apps) > 0 {
		parts = append(parts, "Process "+strings.Join(apps, ", "))
	}
	if len(parts) == 0 {
		return nil
	}
	return fmt.Errorf("%[1]s is using %[2]s. Turn it off first, then %[3]s.", strings.Join(parts, ", "), p.Name, ops[action].verb)
}

func inside(path, dir string) bool { return path == dir || strings.HasPrefix(path, dir+"/") }

// users scans the visible processes: if a qemu disk file is in it, it is a VM; for the rest check the command line and working directory
func users(dir string) (vms, apps []string) {
	ents, _ := os.ReadDir("/proc")
	me := os.Getpid()
	for _, e := range ents {
		pid := e.Name()
		if pid[0] < '0' || pid[0] > '9' || pid == fmt.Sprint(me) {
			continue
		}
		raw, err := os.ReadFile("/proc/" + pid + "/cmdline")
		if err != nil || len(raw) == 0 {
			continue
		}
		args := strings.Split(strings.TrimRight(string(raw), "\x00"), "\x00")
		if strings.Contains(filepath.Base(args[0]), "qemu-system") {
			if name := vmOn(args, dir); name != "" && !slices.Contains(vms, name) {
				vms = append(vms, name)
			}
			continue
		}
		cwd, _ := os.Readlink("/proc/" + pid + "/cwd")
		hit := inside(cwd, dir)
		for _, a := range args[1:] {
			hit = hit || inside(a, dir)
		}
		if comm, _ := os.ReadFile("/proc/" + pid + "/comm"); hit && len(comm) > 0 {
			if n := strings.TrimSpace(string(comm)); !slices.Contains(apps, n) {
				apps = append(apps, n)
			}
		}
	}
	return vms, apps
}

// vmOn is this VM's folder name (that is, its name); empty when the disk is not in dir
func vmOn(args []string, dir string) string {
	for _, a := range args {
		i := strings.Index(a, dir+"/")
		if i < 0 {
			continue
		}
		file := a[i:]
		if j := strings.IndexAny(file, `",}`); j > 0 {
			file = file[:j]
		}
		return filepath.Base(filepath.Dir(file))
	}
	return ""
}

// containersOn are the running containers that mount a folder under dir
func containersOn(ctx context.Context, dir string) []string {
	ids, err := exec.CommandContext(ctx, "docker", "ps", "-q").Output()
	if err != nil || len(strings.TrimSpace(string(ids))) == 0 {
		return nil
	}
	args := append([]string{"inspect", "--format", `{{.Name}}{{range .Mounts}}|{{.Source}}{{end}}`}, strings.Fields(string(ids))...)
	out, err := exec.CommandContext(ctx, "docker", args...).Output()
	if err != nil {
		return nil
	}
	var names []string
	for line := range strings.Lines(string(out)) {
		f := strings.Split(strings.TrimSpace(line), "|")
		for _, src := range f[1:] {
			if inside(src, dir) {
				names = append(names, strings.TrimPrefix(f[0], "/"))
				break
			}
		}
	}
	return names
}

// friendly turns English errors from the component into readable text
func friendly(err error, pool string) error {
	if err != nil && strings.Contains(err.Error(), "target is busy") {
		return errors.New(pool + " is in use. Someone may be accessing it through a shared folder. Try again later.")
	}
	return err
}

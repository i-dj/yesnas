// Package pools runs storage operations that need root: create, mount, format, delete, expand, replace drive, check, drive testing.
// It runs in a separate root process (yesnas-helper) and does not trust the caller: every operation rereads the drives and checks.
package pools

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"time"

	"yesnas/internal/storage"
)

type Request struct {
	Pool  string   `json:"pool"`
	Name  string   `json:"name"`
	Disks []string `json:"disks"` // drives for creating; other operations use only the first
	From  string   `json:"from"`  // the drive to be replaced
	Level string   `json:"level"`
	FS    string   `json:"fs"`
	Enc   bool     `json:"enc"`
	Full  bool     `json:"full"` // full test
	// After creating, save the USB-stick system to this storage pool (useful only in temporary mode of a USB-stick system)
	System bool   `json:"system"`
	Mode   string `json:"mode"` // run from memory or from the USB stick, see runMode
	Rest   bool   `json:"rest"` // bootdrive: make a storage pool in the space left on the drive
	// Auto: mounted on its own when the drive appears; refused for a pool the user unmounted
	Auto bool `json:"auto"`
}

type Result struct {
	Message string `json:"message"` // written into the system events
	Key     string `json:"key,omitempty"`
	ID      string `json:"id,omitempty"` // the newly created storage pool
}

var errKept = errors.New("YesNAS itself is saved on this pool, so it can't be unmounted, formatted or deleted")

// Manager does one thing at a time.
type Manager struct {
	UID, GID int // the new storage pool is owned by this user
	mu       sync.Mutex

	made string // the storage pool just created, protected by mu

	saved sync.Mutex
	st    *state

	reading sync.Mutex
	smarts  map[string]reading
}

func (m *Manager) Do(ctx context.Context, action string, r Request) (Result, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.made = ""
	msg, err := m.do(ctx, action, r)
	out := Result{Message: msg, ID: m.made}
	if action == "key" && err == nil {
		b, e := os.ReadFile((&target{uuid: r.Pool}).keyFile())
		if out.Key, err = string(b), e; e != nil {
			err = errors.New("This NAS doesn't have the key for this pool")
		}
	}
	return out, err
}

func (m *Manager) do(ctx context.Context, action string, r Request) (string, error) {
	tree, err := storage.ReadBlocks(ctx)
	if err != nil {
		return "", err
	}
	disk := ""
	if len(r.Disks) > 0 {
		disk = r.Disks[0]
	}
	switch action {
	case "create":
		s := spec{name: r.Name, level: r.Level, fs: r.FS, enc: r.Enc}
		if err := s.check(len(r.Disks)); err != nil {
			return "", err
		}
		if err := taken(tree, s.name, ""); err != nil {
			return "", err
		}
		ds, err := pick(tree, r.Disks)
		if err != nil {
			return "", err
		}
		msg := fmt.Sprintf("Created pool %s (%s · %d drives)", r.Name, r.Level, len(ds))
		id, err := m.build(ctx, ds, s)
		m.made = id
		if err != nil || !r.System {
			return msg, err
		}
		// the storage pool is already created; failing to save the system does not count as a creation failure
		if err := saveSystem(ctx, id, s.enc); err != nil {
			return msg + "; couldn't save the system settings: " + err.Error(), nil
		}
		return msg + ". The system is kept here from the next restart", nil
	case "account":
		return "The account name changes after a restart", nameAccount(r.Name)
	case "erase":
		return "Erased drive " + disk, erase(ctx, tree, disk)
	case "install":
		return "Installed the system on drive " + disk, m.install(ctx, tree, disk, r.Name)
	case "refresh":
		return "Updated the system on drive " + disk, updateSystem(ctx, tree, disk)
	case "bootdrive":
		return "Made drive " + disk + " the boot drive", m.bootDrive(ctx, tree, disk, r.Name, r.Rest)
	case "stick":
		return "Created pool " + r.Name + " in the free space of the USB stick", m.stick(ctx, tree, r.Name)
	case "runmode":
		return "Run mode saved", runMode(ctx, r.Mode)
	case "adopt":
		return "The saved system is used from the next restart", persist(ctx, "--adopt", r.Pool)
	case "forget":
		return "Erased the old saved system", persist(ctx, "--forget", r.Pool)
	case "test":
		return "Started testing drive " + disk, m.test(ctx, tree, disk, r.Full)
	case "locate":
		return "Blinking the light of drive " + disk, locate(tree, disk)
	case "wipe":
		return "Erased drive " + disk, wipeOld(ctx, tree, disk)
	}

	t, err := find(tree, r.Pool)
	if err != nil {
		return "", err
	}
	name := cmp.Or(t.label, t.fs+"-"+t.uuid[:4])
	if (action == "delete" || action == "format" || action == "unmount" || action == "eject") && t.uuid == storage.KeptPool() {
		return "", errKept
	}
	if action == "rename" || action == "format" {
		if err := taken(tree, r.Name, t.uuid); err != nil {
			return "", err
		}
	}
	switch action {
	case "mount":
		if len(t.mounts) > 0 {
			return "", errors.New("Already mounted")
		}
		if r.Auto && leftUnmounted(t.uuid) {
			return "", errors.New(storage.LeftUnmounted)
		}
		dir, err := m.mount(ctx, t)
		if err == nil {
			keepUnmounted(t.uuid, false)
		}
		return fmt.Sprintf("Mounted %s at %s", name, dir), err
	case "unmount":
		err := unmount(ctx, t)
		if err == nil {
			keepUnmounted(t.uuid, true)
		}
		return name + " unmounted", err
	case "eject":
		return name + " ejected. You can unplug it now", eject(ctx, t)
	case "rename":
		return fmt.Sprintf("Renamed %s to %s", name, r.Name), t.rename(ctx, r.Name)
	case "delete":
		return fmt.Sprintf("Deleted pool %s", name), m.remove(ctx, t)
	case "format":
		return m.format(ctx, t, name, r)
	case "expand":
		return fmt.Sprintf("Started expanding %s with %s", name, disk), m.expand(ctx, tree, t, disk)
	case "replace":
		return fmt.Sprintf("Started replacing a drive in %s: %s → %s", name, cmp.Or(r.From, "missing drive"), disk), m.replace(ctx, tree, t, r.From, disk)
	case "spare":
		if disk == "" {
			return "", errors.New("Choose a drive")
		}
		return fmt.Sprintf("Set %s as the hot spare for %s", disk, name), m.setSpare(ctx, tree, t, disk)
	case "unspare":
		return "Removed the hot spare from " + name, m.setSpare(ctx, tree, t, "")
	case "scrub":
		return "Started checking the data of " + name, m.scrub(ctx, t)
	case "bench":
		read, write, err := m.bench(ctx, t)
		return fmt.Sprintf("Speed test of %s finished: read %.0f MB/s, write %.0f MB/s", name, read, write), err
	case "system":
		return fmt.Sprintf("The system is kept on %s from the next restart", name), saveSystem(ctx, t.uuid, t.enc)
	case "key":
		if !t.enc {
			return "", errors.New("This pool isn't encrypted")
		}
		return fmt.Sprintf("Viewed the key for %s", name), nil
	}
	return "", errors.New("Unknown action")
}

func (m *Manager) remove(ctx context.Context, t *target) error {
	if err := t.erasable(); err != nil {
		return err
	}
	for _, m := range t.members {
		for _, part := range m.disk.Children {
			if leftover(part) && part.UUID != "" && slices.ContainsFunc(part.Mountpoints, func(x string) bool { return x != "" }) {
				if err := unmount(ctx, &target{uuid: part.UUID, mounts: slices.DeleteFunc(slices.Clone(part.Mountpoints), func(x string) bool { return x == "" })}); err != nil {
					return err
				}
			}
		}
	}
	if err := unmount(ctx, t); err != nil {
		return err
	}
	if err := t.erase(ctx); err != nil {
		return err
	}
	m.state(func(s *state) {
		delete(s.Grow, t.uuid)
		delete(s.Replaced, t.uuid)
		delete(s.Checking, t.uuid)
		delete(s.Scrubs, t.uuid)
		delete(s.Bench, t.uuid)
		delete(s.Dirs, t.uuid)
	})
	return nil
}

// format rebuilds with the same drives, RAID type and encryption; before wiping, it confirms the rest can be completed.
func (m *Manager) format(ctx context.Context, t *target, name string, r Request) (string, error) {
	var disks []block
	a, _ := storage.ReadArray(t.md)
	for _, x := range t.members {
		if role := a.Members[x.node.Kname]; role != "spare" && role != "faulty" {
			disks = append(disks, x.disk)
		}
	}
	// after formatting it is still mounted at the original directory, so settings using this directory need no change
	s := spec{name: r.Name, level: r.Level, fs: cmp.Or(r.FS, "btrfs"), enc: t.enc, dir: m.state(nil).Dirs[t.uuid]}
	if err := s.check(len(disks)); err != nil {
		return "", err
	}
	if err := m.remove(ctx, t); err != nil {
		return "", err
	}
	_, err := m.build(ctx, disks, s)
	return fmt.Sprintf("Formatted %s as %s", name, r.Name), err
}

func (t *target) rename(ctx context.Context, name string) error {
	if err := checkName(name, t.fs); err != nil {
		return err
	}
	// make the system reread the name, so the list shows it right away
	defer func() { _ = run(ctx, "udevadm", "trigger", "--settle", "/dev/"+t.dev) }()
	switch {
	case t.enc:
		return run(ctx, "cryptsetup", "config", "--label", name, "/dev/"+t.dev)
	case t.fs == "btrfs" && len(t.mounts) > 0:
		return run(ctx, "btrfs", "filesystem", "label", t.mounts[0], name)
	case t.fs == "ext4":
		return run(ctx, "e2label", "/dev/"+t.dev, name)
	}
	return errors.New("Mount it first, or this file system doesn't support renaming")
}

// refresh makes the system re-identify what is on the device and waits for it to finish. When udev is handling the previous event it misses new writes,
// and then the device never appears in /dev/disk/by-uuid, and mounting waits until it times out.
func refresh(ctx context.Context, dev string) {
	settle(ctx)
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	_ = run(ctx, "udevadm", "trigger", "--action=change", "--settle", dev)
}

func settle(ctx context.Context) { _ = run(ctx, "udevadm", "settle", "--timeout=15") }

func run(ctx context.Context, name string, args ...string) error {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = append(os.Environ(), "LC_ALL=C")
	cmd.WaitDelay = 3 * time.Second // mdadm may leave background processes behind; do not wait for them
	out, err := cmd.CombinedOutput()
	if err != nil && !errors.Is(err, exec.ErrWaitDelay) {
		lines := strings.Split(strings.TrimSpace(string(out)), "\n")
		return fmt.Errorf("%s: %s", name, cmp.Or(lines[len(lines)-1], err.Error()))
	}
	return nil
}

// persistTool exists only on a USB-stick system: it copies the changes since this boot to the storage pool, and boots from there afterward.
const persistTool = "/usr/local/libexec/yesnas-persist"

// saveSystem saves the USB-stick system to a storage pool; an encrypted storage pool is not yet unlocked at boot and cannot be used.
func saveSystem(ctx context.Context, uuid string, enc bool) error {
	if enc {
		return errors.New("Encrypted pools are still locked at startup, so the system can't be kept on one")
	}
	return persist(ctx, uuid)
}

func persist(ctx context.Context, args ...string) error {
	if _, err := os.Stat(persistTool); err != nil {
		return errors.New("Only the USB system needs this")
	}
	out, err := exec.CommandContext(ctx, persistTool, args...).CombinedOutput()
	if err != nil {
		lines := strings.Split(strings.TrimSpace(string(out)), "\n")
		return fmt.Errorf("%s", cmp.Or(lines[len(lines)-1], err.Error()))
	}
	return nil
}

package vm

// Optical discs, additional virtual drives and network cards, shared folders.
//
// Except for discs and a fixed IP, all take effect at the next start after saving; when running, change them first, then restart the app.

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sys/unix"
	"yesnas/internal/events"
	"yesnas/internal/sharing"
	"yesnas/internal/vmhost"
)

// Disk is a virtual drive other than the system drive. An Own one is in the VM's own folder and is deleted with it when removed; others are existing files and stay after removal.
type Disk struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Path   string `json:"path"`
	Format string `json:"format"`
	Size   int64  `json:"size"`
	T      int64  `json:"t"` // time it was added; snapshots earlier than it do not have this drive
	Own    bool   `json:"own"`
}

// Nic is a network card other than the first.
type Nic struct {
	ID    string `json:"id"`
	Net   string `json:"net"`
	MAC   string `json:"mac"`
	Fixed string `json:"fixed"`
}

// Folder is a folder shared to the VM; Tag is the name when mounted in Linux; for Windows see tools.go.
type Folder struct {
	ID   string `json:"id"`
	Path string `json:"path"`
	Tag  string `json:"tag"`
	RO   bool   `json:"readonly"`
}

const (
	mostDisks   = 4
	mostNics    = 3
	mostFolders = 6
)

var (
	errLive   = errors.New("Before changing hardware, delete snapshots taken while the VM was running, or you won't be able to roll back to them.")
	diskTypes = []string{".qcow2", ".img", ".raw", ".vmdk", ".vdi", ".vhd", ".vhdx"}
)

func newMAC() string {
	b := make([]byte, 3)
	_, _ = rand.Read(b)
	return fmt.Sprintf("52:54:00:%02x:%02x:%02x", b[0], b[1], b[2])
}

// shape is the hardware decided at start; if it differs from the running one, a restart is needed to take effect.
func (v VM) shape() string {
	out := []string{}
	for _, d := range v.Disks {
		out = append(out, d.ID)
	}
	for _, n := range v.Nics {
		out = append(out, n.ID)
	}
	if v.Kind == "windows" { // when a folder changes only the disc is swapped, no restart needed
		out = append(out, "tools")
	} else {
		for _, f := range v.Folders {
			out = append(out, f.ID)
		}
	}
	return fmt.Sprintf("%s|%d %d %s", strings.Join(out, " "), v.CPU, v.RAM, v.Net)
}

// snapped are the additional drives included in the snapshot at time t; only qcow2 can hold snapshots.
func (v VM) snapped(t int64) []Disk {
	return slices.DeleteFunc(slices.Clone(v.Disks), func(d Disk) bool { return d.Format != "qcow2" || d.T > t })
}

func (d Disk) node() string { return "d" + d.ID }

// extra is the start parameters for this hardware; placed last, so the original hardware keeps its position in the VM.
func (v VM) extra(fd int) []string {
	out := []string{}
	win := v.Kind == "windows"
	for i, d := range v.Disks {
		file := map[string]any{"driver": "file", "filename": d.Path}
		b := map[string]any{"node-name": d.node(), "driver": d.Format, "file": file}
		if d.Format == "qcow2" || d.Format == "raw" {
			b["discard"], file["discard"] = "unmap", "unmap"
		}
		dev := "virtio-blk-pci"
		if win {
			dev = fmt.Sprintf("ide-hd,bus=ide.%d,rotation_rate=1", i+2)
		}
		out = append(out, "-blockdev", node(b), "-device", dev+",drive="+d.node()+",serial="+d.ID)
	}
	card := "virtio-net-pci"
	if win {
		card = "e1000e"
	}
	for _, n := range v.Nics {
		if n.Net == "lan" {
			out = append(out, "-netdev", "tap,id=n"+n.ID+",fd="+strconv.Itoa(fd))
			fd++
		} else {
			out = append(out, "-netdev", "user,id=n"+n.ID)
		}
		out = append(out, "-device", card+",netdev=n"+n.ID+",mac="+n.MAC+",romfile=")
	}
	if win {
		return out
	}
	for _, f := range v.Folders {
		ro := ""
		if f.RO {
			ro = ",readonly=on"
		}
		// none: on the NAS all belong to the user running YesNAS, so permissions follow those on the NAS
		out = append(out, "-fsdev", "local,id=f"+f.ID+",path="+strings.ReplaceAll(f.Path, ",", ",,")+",security_model=none,multidevs=remap"+ro, "-device", "virtio-9p-pci,fsdev=f"+f.ID+",mount_tag="+f.Tag)
	}
	return out
}

/* —— Optical disc —— */

// insert swaps the disc, ejecting when p is empty; takes effect immediately when running.
func (s *Service) insert(ctx context.Context, v VM, on bool, p string) error {
	var err error
	if p != "" {
		if p, err = s.checkISO(p); err != nil {
			return err
		}
	}
	if on {
		err = qmp(ctx, s.run(v.ID, "qmp"), func(do func(string, any, any) error) error {
			var l []struct {
				Qdev      string
				Removable bool
			}
			if err := do("query-block", nil, &l); err != nil {
				return err
			}
			i := slices.IndexFunc(l, func(b struct {
				Qdev      string
				Removable bool
			}) bool {
				return b.Removable && b.Qdev != "" && b.Qdev != "tools"
			})
			switch {
			case i < 0:
				return errors.New("This VM started without a CD drive. Shut it down and try again.")
			case p == "":
				return do("eject", map[string]any{"id": l[i].Qdev, "force": true}, nil)
			}
			return do("blockdev-change-medium", map[string]any{"id": l[i].Qdev, "filename": p, "format": "raw", "read-only-mode": "read-only", "force": true}, nil)
		})
	}
	if err != nil {
		return err
	}
	return s.edit(v.ID, func(x *VM) { x.ISO = p })
}

// order changes the boot order; also changed immediately when running, and the next restart uses the new order with no shutdown needed.
func (s *Service) order(ctx context.Context, v VM, on, cd bool) error {
	v.CDFirst = cd
	if on {
		err := qmp(ctx, s.run(v.ID, "qmp"), func(do func(string, any, any) error) error {
			return do("qom-set", map[string]any{"path": "/machine/peripheral/cd0", "property": "bootindex", "value": v.cdIndex()}, nil)
		})
		if err != nil {
			return err
		}
	}
	return s.edit(v.ID, func(x *VM) { x.CDFirst = cd })
}

/* —— Drive —— */

func (s *Service) addDisk(ctx context.Context, v VM, size int, p string) error {
	if len(v.Disks) >= mostDisks {
		return fmt.Errorf("You can add up to %d more drives", mostDisks)
	}
	d := Disk{ID: newID(), T: time.Now().UnixMilli(), Format: "qcow2", Own: p == ""}
	if d.Own {
		if size < 1 || size > 4096 {
			return errors.New("Drive size must be 1–4096 GB")
		}
		if _, err := os.Stat(v.disk()); err != nil {
			return errors.New("Couldn't find the virtual disk. The storage pool may not be mounted.")
		}
		d.Name, d.Size, d.Path = "New drive", int64(size)<<30, filepath.Join(v.Dir, "disk-"+d.ID+".qcow2")
		if err := img(ctx, "create", "-q", "-f", "qcow2", d.Path, strconv.Itoa(size)+"G"); err != nil {
			return err
		}
	} else {
		var err error
		if d.Path, err = s.inside(p); err != nil {
			return err
		}
		if err = s.diskFree(d.Path); err != nil {
			return err
		}
		d.Name = filepath.Base(d.Path)
		if d.Format, d.Size, err = probe(ctx, d.Path); err != nil {
			return err
		}
	}
	err := s.edit(v.ID, func(x *VM) { x.Disks = append(slices.Clone(x.Disks), d) })
	if err != nil && d.Own {
		_ = os.Remove(d.Path)
	}
	if err == nil {
		s.rec.Record(events.Info, source, fmt.Sprintf("%s: added drive %s", v.Name, d.Name))
	}
	return err
}

// diskFree checks that the file is not in use by a VM.
func (s *Service) diskFree(p string) error {
	i, err := os.Stat(p)
	if err != nil || !i.Mode().IsRegular() || !slices.Contains(diskTypes, strings.ToLower(filepath.Ext(p))) {
		return errors.New("Choose a virtual disk file")
	}
	if unix.Access(p, unix.R_OK|unix.W_OK) != nil {
		return errors.New("No permission to read or write this file")
	}
	return s.owned(p)
}

// owned reports an error when the file is already a drive of some VM.
func (s *Service) owned(p string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, v := range s.list {
		if strings.HasPrefix(p, v.Dir+"/") || slices.ContainsFunc(v.Disks, func(d Disk) bool { return d.Path == p }) {
			return fmt.Errorf("This file is a drive of %s", v.Name)
		}
	}
	return nil
}

// probe checks what format it is. Ones that involve other files are not accepted: otherwise other files on this NAS could be read.
func probe(ctx context.Context, p string) (string, int64, error) {
	b, err := exec.CommandContext(ctx, "qemu-img", "info", "--output=json", p).Output()
	var r struct {
		Format  string
		Size    int64  `json:"virtual-size"`
		Backing string `json:"backing-filename"`
		More    struct {
			Data struct {
				File    string `json:"data-file"`
				Extents []struct{ Filename string }
			}
		} `json:"format-specific"`
	}
	if err != nil || json.Unmarshal(b, &r) != nil {
		return "", 0, errors.New("Couldn't read this file. It may be damaged or in use.")
	}
	if !slices.Contains([]string{"qcow2", "raw", "vmdk", "vdi", "vpc", "vhdx"}, r.Format) {
		return "", 0, errors.New("This disk format isn't supported")
	}
	if r.Backing != "" || r.More.Data.File != "" || slices.ContainsFunc(r.More.Data.Extents, func(x struct{ Filename string }) bool { return x.Filename != p }) {
		return "", 0, errors.New("This disk consists of multiple files. Merge them into one first.")
	}
	return r.Format, r.Size, nil
}

func (s *Service) dropDisk(v VM, n now, id string) error {
	i := slices.IndexFunc(v.Disks, func(d Disk) bool { return d.ID == id })
	if i < 0 {
		return nil
	}
	d := v.Disks[i]
	if d.Own && n.State != "stopped" {
		return errors.New("Shut down the VM first")
	}
	if err := s.edit(v.ID, func(x *VM) {
		x.Disks = slices.DeleteFunc(slices.Clone(x.Disks), func(d Disk) bool { return d.ID == id })
	}); err != nil {
		return err
	}
	if d.Own && filepath.Dir(d.Path) == v.Dir {
		_ = os.Remove(d.Path)
	}
	s.rec.Record(events.Warn, source, fmt.Sprintf("%s: removed drive %s", v.Name, d.Name))
	return nil
}

/* —— Network card —— */

func (s *Service) addNic(v VM, net string) error {
	if net != "nat" && net != "lan" {
		return errors.New("Invalid network type")
	}
	if len(v.Nics) >= mostNics {
		return fmt.Errorf("You can add up to %d more network adapters", mostNics)
	}
	return s.edit(v.ID, func(x *VM) { x.Nics = append(slices.Clone(x.Nics), Nic{ID: newID(), Net: net, MAC: newMAC()}) })
}

func (s *Service) dropNic(ctx context.Context, v VM, n now, id string) error {
	if n.State == "stopped" && slices.ContainsFunc(v.Nics, func(n Nic) bool { return n.ID == id }) {
		_ = ask(ctx, "remove", vmhost.Request{ID: id}, &vmhost.Reply{})
	}
	return s.edit(v.ID, func(x *VM) { x.Nics = slices.DeleteFunc(slices.Clone(x.Nics), func(n Nic) bool { return n.ID == id }) })
}

// fix fixes a network card's IP; empty changes it back to assigned by the router; empty id means the first network card. Takes effect the next time the VM connects to the network.
func (s *Service) fix(ctx context.Context, v VM, id, ip string) error {
	i := slices.IndexFunc(v.Nics, func(n Nic) bool { return n.ID == id })
	if id != "" && i < 0 {
		return errors.New("Network adapter not found")
	}
	if id == "" && v.Net != "lan" || i >= 0 && v.Nics[i].Net != "lan" {
		return errors.New("You can set the IP manually only when the VM has its own IP on the local network")
	}
	if ip != "" {
		a, err := netip.ParseAddr(ip)
		if err != nil || !a.Is4() {
			return errors.New("Invalid IP address")
		}
		ip = a.String()
	}
	s.mu.Lock()
	for _, x := range s.list {
		for _, n := range append([]Nic{{Fixed: x.Fixed}}, x.Nics...) {
			if ip != "" && n.Fixed == ip && (x.ID != v.ID || n.ID != id) {
				s.mu.Unlock()
				return errors.New("This IP is already assigned to " + x.Name)
			}
		}
	}
	s.mu.Unlock()
	mac := v.MAC
	if i >= 0 {
		mac = v.Nics[i].MAC
	}
	if err := ask(ctx, "fixed", vmhost.Request{ID: cmp.Or(id, v.ID), MAC: mac, IP: ip}, &vmhost.Reply{}); err != nil {
		if err.Error() == "Unknown action" {
			return errors.New("Update the system components to set the IP manually")
		}
		return err
	}
	return s.edit(v.ID, func(x *VM) {
		if id == "" {
			x.Fixed = ip
			return
		}
		x.Nics = slices.Clone(x.Nics)
		for i := range x.Nics {
			if x.Nics[i].ID == id {
				x.Nics[i].Fixed = ip
			}
		}
	})
}

/* —— Shared folder —— */

// inside is the actual path in the storage pool.
func (s *Service) inside(p string) (string, error) {
	p, err := filepath.EvalSymlinks(filepath.Clean(p))
	if err != nil || !slices.ContainsFunc(s.vols.Volumes(), func(v sharing.Volume) bool { return strings.HasPrefix(p, strings.TrimSuffix(v.Path, "/")+"/") }) {
		return "", errors.New("Choose a file or folder in a storage pool")
	}
	return p, nil
}

func (s *Service) addFolder(ctx context.Context, v VM, p string, ro bool) error {
	if len(v.Folders) >= mostFolders {
		return fmt.Errorf("Up to %d shared folders", mostFolders)
	}
	p, err := s.inside(p)
	if err != nil {
		return err
	}
	if i, err := os.Stat(p); err != nil || !i.IsDir() || unix.Access(p, unix.R_OK|unix.X_OK) != nil {
		return errors.New("Couldn't open this folder")
	}
	s.mu.Lock()
	for _, x := range s.list { // so the VM does not edit its own or someone else's drive
		if strings.HasPrefix(x.Dir+"/", p+"/") || strings.HasPrefix(p+"/", x.Dir+"/") {
			s.mu.Unlock()
			return errors.New("This folder contains VM drives. Choose another folder.")
		}
	}
	s.mu.Unlock()
	if slices.ContainsFunc(v.Folders, func(f Folder) bool { return f.Path == p }) {
		return errors.New("This folder has already been added")
	}
	f := Folder{ID: newID(), Path: p, RO: ro}
	err = s.edit(v.ID, func(x *VM) {
		// in the VM they are mounted as share1, share2 at /mnt/share1…; numbers of deleted ones are not reused:
		// otherwise a new folder would take the old one's place, and mounts already written in the VM would point to another folder
		n := x.Shares
		for _, y := range x.Folders {
			if i, err := strconv.Atoi(strings.TrimPrefix(y.Tag, "share")); err == nil && i > n {
				n = i
			}
		}
		f.Tag, x.Shares = "share"+strconv.Itoa(n+1), n+1
		x.Folders = append(slices.Clone(x.Folders), f)
	})
	if err == nil && v.Kind == "windows" {
		if err = s.grant(ctx, v.ID); err != nil {
			_ = s.edit(v.ID, func(x *VM) { x.Folders = v.Folders })
		}
	}
	if err == nil {
		s.rec.Record(events.Info, source, fmt.Sprintf("%s: shared folder %s", v.Name, p))
	}
	return err
}

func (s *Service) dropFolder(ctx context.Context, v VM, id string) error {
	err := s.edit(v.ID, func(x *VM) {
		x.Folders = slices.DeleteFunc(slices.Clone(x.Folders), func(f Folder) bool { return f.ID == id })
	})
	if err == nil && v.Kind == "windows" {
		err = s.grant(ctx, v.ID)
	}
	return err
}

func (v VM) nicIDs() (out []string) {
	for _, n := range v.Nics {
		out = append(out, n.ID)
	}
	return out
}

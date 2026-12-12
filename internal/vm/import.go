package vm

// Import VM files downloaded from the internet: unpack and convert to qcow2, leaving the original file unchanged.

import (
	"archive/tar"
	"archive/zip"
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"yesnas/internal/steady"
)

// importing is put in VM.Image to mean the import is not yet done.
const importing = "file"

// packed means compressed, with a virtual drive inside; ova is a tar package.
var packed = []string{".ova", ".zip", ".gz", ".xz"}

func isDisk(name string) bool { return slices.Contains(diskTypes, strings.ToLower(filepath.Ext(name))) }

// importable is for automatic lookup: for an archive, the name must show it contains a virtual drive.
func importable(name string) bool {
	ext := strings.ToLower(filepath.Ext(name))
	return isDisk(name) || ext == ".ova" || slices.Contains(packed, ext) && isDisk(name[:len(name)-len(ext)])
}

func (s *Service) checkImport(p string) (string, error) {
	p, err := s.inside(p)
	if err != nil {
		return "", err
	}
	if i, err := os.Stat(p); err != nil || !i.Mode().IsRegular() || !isDisk(p) && !slices.Contains(packed, strings.ToLower(filepath.Ext(p))) {
		return "", errors.New("Choose a VM file")
	}
	if arm.MatchString(filepath.Base(p)) {
		return "", errors.New("This is an ARM system, which this NAS can't run. Download the amd64 (x86_64) version.")
	}
	f, err := steady.Open(p)
	if err != nil {
		return "", errors.New("No permission to read this file")
	}
	return p, errors.Join(f.Close(), s.owned(p))
}

// foreign says from the name whether it is a drive from software like VMware: the system inside may not have virtio drivers, so SATA and an Intel network card are used.
func foreign(name string) bool {
	n := strings.ToLower(name)
	return slices.ContainsFunc([]string{".ova", ".vmdk", ".vdi", ".vhd", ".vhdx"}, func(x string) bool { return strings.HasSuffix(n, x) || strings.Contains(n, x+".") })
}

// bring turns v.Import into the system drive; when an OVA has several drives, the rest become additional drives.
func (s *Service) bring(ctx context.Context, v VM, step func(float64)) (VM, error) {
	tmp := filepath.Join(v.Dir, "import")
	if _, err := os.Stat(v.Dir); err != nil {
		return v, errors.New("Couldn't find the VM's folder. The storage pool may not be mounted.")
	}
	_ = os.RemoveAll(tmp)
	if err := os.Mkdir(tmp, 0o700); err != nil {
		return v, err
	}
	defer os.RemoveAll(tmp)
	from, at := []string{v.Import}, 0.0
	if !isDisk(v.Import) {
		var err error
		if from, err = unpack(ctx, v.Import, tmp, func(p float64) { step(p / 2) }); err != nil {
			return v, err
		}
		at = 50
	}
	v.Disks = nil
	for i, p := range from {
		format, size, err := probe(ctx, p)
		if err != nil {
			return v, err
		}
		to := filepath.Join(tmp, fmt.Sprintf("new-%d.qcow2", i))
		part := (100 - at) / float64(len(from))
		if err := convert(ctx, format, p, to, func(p float64) { step(at + (float64(i)+p/100)*part) }); err != nil {
			return v, err
		}
		if p != v.Import {
			_ = os.Remove(p) // extracted ones, to save space
		}
		gb := int((size + 1<<30 - 1) >> 30)
		if i > 0 {
			d := Disk{ID: newID(), Name: "New drive", Format: "qcow2", Size: size, T: time.Now().UnixMilli(), Own: true}
			d.Path = filepath.Join(v.Dir, "disk-"+d.ID+".qcow2")
			if err := os.Rename(to, d.Path); err != nil {
				return v, err
			}
			v.Disks = append(v.Disks, d)
			continue
		}
		v.Disk = max(v.Disk, gb)
		if err := img(ctx, "resize", "-q", "-f", "qcow2", to, strconv.Itoa(v.Disk)+"G"); err != nil {
			return v, err
		}
		head := filepath.Join(tmp, "head")
		if err := img(ctx, "dd", "-f", "qcow2", "-O", "raw", "bs=64k", "count=1", "if="+to, "of="+head); err != nil {
			return v, err
		}
		b, err := os.ReadFile(head)
		if err != nil {
			return v, err
		}
		v.BIOS = bios(b)
		if err := os.Rename(to, v.disk()); err != nil {
			return v, err
		}
	}
	v.Import, v.Image = "", ""
	return v, nil
}

// unpack extracts the virtual drive inside. File names are chosen by us; paths inside the archive are not used.
func unpack(ctx context.Context, p, dir string, step func(float64)) ([]string, error) {
	f, err := steady.Open(p)
	if err != nil {
		return nil, errors.New("Couldn't find the original file")
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	in := &meter{Reader: f, ctx: ctx, total: info.Size(), step: step}
	out := []string{}
	put := func(name string, r io.Reader) error {
		to := filepath.Join(dir, fmt.Sprintf("old-%d%s", len(out), strings.ToLower(filepath.Ext(name))))
		w, err := os.OpenFile(to, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err != nil {
			return err
		}
		out = append(out, to)
		_, err = io.Copy(sparse{w}, r)
		if at, e := w.Seek(0, io.SeekCurrent); err == nil && e == nil {
			err = w.Truncate(at)
		}
		return errors.Join(err, w.Close())
	}
	broken := func(err error) error {
		switch {
		case ctx.Err() != nil:
			return ctx.Err()
		case err != nil && strings.Contains(err.Error(), "no space"):
			return errors.New("Not enough space at this location")
		}
		return errors.New("Couldn't extract it. The file may be incomplete.")
	}
	inner := strings.TrimSuffix(filepath.Base(p), filepath.Ext(p))
	if !isDisk(inner) {
		inner += ".img"
	}
	switch strings.ToLower(filepath.Ext(p)) {
	case ".ova":
		for t := tar.NewReader(in); ; {
			h, err := t.Next()
			if err == io.EOF {
				break
			}
			if err == nil && h.Typeflag == tar.TypeReg && isDisk(h.Name) && len(out) <= mostDisks {
				err = put(h.Name, t)
			}
			if err != nil {
				return nil, broken(err)
			}
		}
	case ".zip":
		z, err := zip.NewReader(f, info.Size())
		if err != nil {
			return nil, broken(err)
		}
		i := slices.IndexFunc(z.File, func(x *zip.File) bool { return isDisk(x.Name) && !strings.Contains(x.Name, "__MACOSX") })
		if i < 0 {
			break
		}
		r, err := z.File[i].Open()
		if err != nil {
			return nil, broken(err)
		}
		defer r.Close()
		if err := put(z.File[i].Name, &meter{Reader: r, ctx: ctx, total: int64(z.File[i].UncompressedSize64), step: step}); err != nil {
			return nil, broken(err)
		}
	case ".gz":
		z, err := gzip.NewReader(in)
		if err != nil {
			return nil, broken(err)
		}
		// OpenWrt images have a signature after them; not counted as corrupt
		if err := put(inner, z); err != nil && !errors.Is(err, gzip.ErrHeader) {
			return nil, broken(err)
		}
	case ".xz":
		cmd := exec.CommandContext(ctx, "xz", "-dc")
		cmd.Stdin = in
		r, err := cmd.StdoutPipe()
		if err != nil {
			return nil, err
		}
		if err := cmd.Start(); err != nil {
			return nil, err
		}
		err = put(inner, r)
		_ = r.Close() // stop xz when it cannot be written
		if err := errors.Join(err, cmd.Wait()); err != nil {
			return nil, broken(err)
		}
	}
	if len(out) == 0 {
		return nil, errors.New("No virtual disk found inside")
	}
	return out, nil
}

// meter reports progress while reading, and stops on cancel.
type meter struct {
	io.Reader
	ctx         context.Context
	have, total int64
	step        func(float64)
	last        time.Time
}

func (m *meter) Read(b []byte) (int, error) {
	if err := m.ctx.Err(); err != nil {
		return 0, err
	}
	n, err := m.Reader.Read(b)
	if m.have += int64(n); m.total > 0 && time.Since(m.last) > time.Second {
		m.last = time.Now()
		m.step(float64(m.have) / float64(m.total) * 100)
	}
	return n, err
}

// sparse skips all-zero parts, so empty areas take no space.
type sparse struct{ *os.File }

var zeros [32 << 10]byte

func (s sparse) Write(b []byte) (int, error) {
	if len(b) <= len(zeros) && bytes.Equal(b, zeros[:len(b)]) {
		_, err := s.Seek(int64(len(b)), io.SeekCurrent)
		return len(b), err
	}
	return s.File.Write(b)
}

// ReadFrom blocks os.File's own, otherwise io.Copy would bypass Write.
func (s sparse) ReadFrom(r io.Reader) (int64, error) {
	return io.Copy(struct{ io.Writer }{s}, r)
}

func convert(ctx context.Context, format, from, to string, step func(float64)) error {
	cmd := exec.CommandContext(ctx, "qemu-img", "convert", "-p", "-f", format, "-O", "qcow2", from, to)
	var bad bytes.Buffer
	cmd.Stderr = &bad
	r, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	l := bufio.NewScanner(r) // looks like "    (12.34/100%)\r"
	l.Split(func(b []byte, end bool) (int, []byte, error) {
		if i := bytes.IndexByte(b, '\r'); i >= 0 {
			return i + 1, b[:i], nil
		}
		if end {
			return len(b), nil, nil
		}
		return 0, nil, nil
	})
	for l.Scan() {
		n, _, _ := strings.Cut(strings.Trim(l.Text(), " ("), "/")
		if p, err := strconv.ParseFloat(n, 64); err == nil {
			step(p)
		}
	}
	if err := cmd.Wait(); err != nil {
		switch {
		case ctx.Err() != nil:
			return ctx.Err()
		case strings.Contains(bad.String(), "No space"):
			return errors.New("Not enough space at this location")
		}
		return errors.New("Couldn't convert it. The file may be incomplete.")
	}
	return nil
}

// bios says from the partition table whether it is legacy boot. When both are supported, legacy is used: some systems keep an EFI partition that has no boot files.
func bios(b []byte) bool {
	if len(b) < 34*512 {
		return true
	}
	boots, active, efi := b[0] != 0, false, false
	for i := range 4 {
		p := b[446+16*i:]
		active = active || p[0] == 0x80
		efi = efi || p[4] == 0xef
	}
	if string(b[512:520]) == "EFI PART" {
		active, efi = false, false
		for e := b[1024 : 34*512]; len(e) >= 128; e = e[128:] {
			active = active || string(e[:16]) == "Hah!IdontNeedEFI"
			efi = efi || bytes.Equal(e[:16], []byte{0x28, 0x73, 0x2a, 0xc1, 0x1f, 0xf8, 0xd2, 0x11, 0xba, 0x4b, 0, 0xa0, 0xc9, 0x3e, 0xc9, 0x3b})
		}
	}
	return boots && active || !efi
}

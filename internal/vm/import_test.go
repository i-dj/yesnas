package vm

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestBios(t *testing.T) {
	esp := []byte{0x28, 0x73, 0x2a, 0xc1, 0x1f, 0xf8, 0xd2, 0x11, 0xba, 0x4b, 0, 0xa0, 0xc9, 0x3e, 0xc9, 0x3b}
	for name, c := range map[string]struct {
		set  func(b []byte)
		want bool
	}{
		"MBR":     {func(b []byte) { b[0], b[446], b[450] = 1, 0x80, 0x83 }, true},
		"MBR+EFI": {func(b []byte) { b[450] = 0xef }, false},
		"GPT EFI": {func(b []byte) { b[0] = 1; copy(b[512:], "EFI PART"); copy(b[1024:], esp) }, false},
		"GPT both": {func(b []byte) {
			b[0] = 1
			copy(b[512:], "EFI PART")
			copy(b[1024:], esp)
			copy(b[1152:], "Hah!IdontNeedEFI")
		}, true},
	} {
		b := make([]byte, 64<<10)
		c.set(b)
		if bios(b) != c.want {
			t.Error(name)
		}
	}
}

func TestImportable(t *testing.T) {
	for n, want := range map[string]bool{"a.OVA": true, "a.qcow2": true, "a.qcow2.xz": true, "a.img.gz": true, "a.zip": false, "a.tar.gz": false, "a.iso": false} {
		if importable(n) != want {
			t.Error(n)
		}
	}
	if !foreign("haos.vmdk.zip") || !foreign("x.OVA") || foreign("x.qcow2.xz") || foreign("x.img") {
		t.Error("foreign")
	}
}

func TestBring(t *testing.T) {
	if _, err := exec.LookPath("qemu-img"); err != nil {
		t.Skip()
	}
	dir := t.TempDir()
	raw := make([]byte, 3<<20)
	copy(raw[1<<20:], "hello")
	raw[0], raw[446], raw[450] = 1, 0x80, 0x83
	file := func(name string) string { return filepath.Join(dir, name) }
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(os.WriteFile(file("a.img"), raw, 0o600))
	must(exec.Command("qemu-img", "convert", "-O", "vmdk", "-o", "subformat=streamOptimized", file("a.img"), file("a.vmdk")).Run())
	disk, err := os.ReadFile(file("a.vmdk"))
	must(err)
	var b bytes.Buffer
	z := gzip.NewWriter(&b)
	_, _ = z.Write(raw)
	must(z.Close())
	b.WriteString("signature after the data")
	must(os.WriteFile(file("a.img.gz"), b.Bytes(), 0o600))
	must(exec.Command("xz", "-k", file("a.img")).Run())
	b.Reset()
	w := tar.NewWriter(&b)
	for _, n := range []string{"a.ovf", "../../x-disk1.vmdk", "x-disk2.vmdk"} {
		must(w.WriteHeader(&tar.Header{Name: n, Mode: 0o600, Size: int64(len(disk)), Typeflag: tar.TypeReg}))
		_, _ = w.Write(disk)
	}
	must(w.Close())
	must(os.WriteFile(file("a.ova"), b.Bytes(), 0o600))
	for name, more := range map[string]int{"a.img": 0, "a.vmdk": 0, "a.img.gz": 0, "a.img.xz": 0, "a.ova": 1} {
		v := VM{Dir: filepath.Join(dir, "vm-"+name), Import: file(name), Image: importing}
		must(os.Mkdir(v.Dir, 0o700))
		v, err := (&Service{}).bring(context.Background(), v, func(float64) {})
		if err != nil || !v.BIOS || v.Disk != 1 || len(v.Disks) != more || v.Image != "" {
			t.Fatal(name, err, v)
		}
		must(exec.Command("qemu-img", "dd", "-f", "qcow2", "-O", "raw", "bs=1M", "count=3", "if="+v.disk(), "of="+file("out")).Run())
		got, err := os.ReadFile(file("out"))
		if err != nil || !bytes.Equal(got, raw) {
			t.Fatal(name, "content differs", err)
		}
		if _, err := os.Stat(filepath.Join(v.Dir, "import")); err == nil {
			t.Fatal("temporary file left behind")
		}
	}
	must(os.WriteFile(file("bad.img.gz"), []byte("no"), 0o600))
	must(os.Mkdir(file("vm-bad"), 0o700))
	if _, err := (&Service{}).bring(context.Background(), VM{Dir: file("vm-bad"), Import: file("bad.img.gz")}, func(float64) {}); err == nil {
		t.Fatal("a bad file should be an error")
	}
}

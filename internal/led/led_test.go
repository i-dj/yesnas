package led

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"unsafe"
)

type fake struct {
	regs   map[byte]byte
	writes [][2]byte
	stuck  bool
}

func (f *fake) read(r byte) (byte, error) { return f.regs[r], nil }
func (f *fake) write(r, v byte) error {
	f.writes = append(f.writes, [2]byte{r, v})
	if !f.stuck {
		f.regs[r] = v
	}
	return nil
}

func TestSteady(t *testing.T) {
	f := &fake{regs: map[byte]byte{0x5a: 0xa5, 0x5b: 0xb5, 0x50: 1}}
	if err := steady(f); err != nil {
		t.Fatal(err)
	}
	if want := [][2]byte{{0x51, 0}, {0xb1, 2}, {0x50, 0}, {0xa0, 1}}; !slices.Equal(f.writes, want) {
		t.Fatal(f.writes)
	}
	if steady(&fake{regs: map[byte]byte{0x5a: 0xa5, 0x5b: 0xb5, 0x50: 1}, stuck: true}) == nil {
		t.Fatal("still blinking must be an error")
	}
	// not that chip; not a single byte may be written
	other := &fake{regs: map[byte]byte{0x5a: 0xa5}}
	if steady(other) == nil || len(other.writes) > 0 {
		t.Fatal(other.writes)
	}
}

func TestFind(t *testing.T) {
	root := t.TempDir()
	for n, name := range map[string]string{"i2c-0": "Synopsys DesignWare I2C adapter\n", "i2c-7": "SMBus I801 adapter at efa0\n"} {
		_ = os.Mkdir(filepath.Join(root, n), 0o755)
		_ = os.WriteFile(filepath.Join(root, n, "name"), []byte(name), 0o644)
	}
	if d, err := find(root); err != nil || d != "/dev/i2c-7" {
		t.Fatal(d, err)
	}
	if _, err := find(t.TempDir()); err == nil {
		t.Fatal("want error")
	}
	if !supported("DXP480T Plus\n") || supported("DXP4800 Plus\n") || supported("") {
		t.Fatal("supported")
	}
	if unsafe.Sizeof(request{}) != 16 {
		t.Fatal("kernel layout")
	}
}

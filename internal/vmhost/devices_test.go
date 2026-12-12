package vmhost

import "testing"

func TestSame(t *testing.T) {
	a := "pci:0000:73:00.0/1d97:1602/S1"
	for b, want := range map[string]bool{
		a: true, "pci:0000:73:00.0/1d97:1602/": true, "pci:0000:73:00.0/1d97:1602/S2": false,
		"pci:0000:74:00.0/1d97:1602/S1": false, "pci:0000:73:00.0/1dee:2268/": false, "usb:1d97:1602/S1": false, "": false,
	} {
		if Same(a, b) != want {
			t.Errorf("%q: want %v", b, want)
		}
	}
	if Same("usb:8087:0033/", "usb:8087:0033/x") {
		t.Error("usb serials differ")
	}
	if Functions("pci:../../x/1/") != nil || Functions("usb:8087:0033/") != nil {
		t.Error("bad id accepted")
	}
}

func TestDevices(t *testing.T) {
	for _, d := range Devices(t.Context()) {
		t.Logf("%+v", d)
		if d.ID == "" || d.Kind == "" || !idMatch.MatchString(d.ID) {
			t.Errorf("bad device %+v", d)
		}
	}
}

func TestBuiltin(t *testing.T) {
	for a, want := range map[string]bool{"0000:00:02.0": true, "0000:01:00.0": false} {
		if builtin(a, "gpu") != want || builtin(a, "net") {
			t.Error(a)
		}
	}
}

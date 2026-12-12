package update

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// liveEnv pretends to boot from a USB stick: returns the boot drive directory and the recorded remount calls.
func liveEnv(t *testing.T, dir string, persistent, drive bool) (string, *[]string) {
	root := t.TempDir()
	usb := filepath.Join(root, "usb")
	_ = os.MkdirAll(filepath.Join(root, "medium"), 0o755)
	if drive {
		_ = os.MkdirAll(filepath.Join(usb, "live"), 0o755)
		_ = os.WriteFile(filepath.Join(usb, "live", "filesystem.squashfs"), nil, 0o644)
	}
	if persistent {
		_ = os.WriteFile(filepath.Join(root, "status"), []byte("active uuid dir\n"), 0o644)
	}
	var calls []string
	old := []any{liveDir, drives, images, storage, keepFor, isVFAT, remount}
	liveDir, drives, storage, keepFor = filepath.Join(root, "medium"), []string{usb}, filepath.Join(root, "status"), dir
	images = filepath.Join(root, "rootfs", "*", "lib")
	isVFAT = func(string) bool { return true }
	remount = func(_ string, mode string) error { calls = append(calls, mode); return nil }
	t.Cleanup(func() {
		liveDir, drives, images, storage, keepFor = old[0].(string), old[1].([]string), old[2].(string), old[3].(string), old[4].(string)
		isVFAT, remount = old[5].(func(string) bool), old[6].(func(string, string) error)
	})
	return usb, &calls
}

// program writes a yesnas that prints build and a matching helper.
func program(t *testing.T, dir, build string) {
	_ = os.MkdirAll(dir, 0o755)
	if err := os.WriteFile(filepath.Join(dir, "yesnas"), []byte("#!/bin/sh\necho "+build+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(dir, "yesnas-helper"), []byte("helper "+build), 0o755)
}

func TestInstallKeepsOnBootDrive(t *testing.T) {
	f := newFake(t)
	dir := installed(t)
	usb, calls := liveEnv(t, dir, false, true)
	m, err := Install(context.Background(), f.signed(), dir)
	if err != nil {
		t.Fatal(err)
	}
	if !m.Lasting {
		t.Fatal("saved to boot drive but not lasting")
	}
	if got := read(t, filepath.Join(usb, keepDir, keepPkg)); got != string(f.file) {
		t.Fatal("package not saved")
	}
	if _, err := os.Stat(filepath.Join(usb, keepDir, keepInfo)); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(*calls, []string{"rw", "ro"}) {
		t.Fatalf("remount calls %v", *calls)
	}
}

func TestInstallLasting(t *testing.T) {
	for _, c := range []struct {
		persistent, drive, want bool
	}{{false, false, false}, {true, false, true}} {
		f := newFake(t)
		dir := installed(t)
		liveEnv(t, dir, c.persistent, c.drive)
		if Keeps() != c.want {
			t.Fatalf("%+v: Keeps() = %v", c, !c.want)
		}
		m, err := Install(context.Background(), f.signed(), dir)
		if err != nil {
			t.Fatal(err)
		}
		if m.Lasting != c.want {
			t.Fatalf("%+v: lasting %v", c, m.Lasting)
		}
	}
}

// keep saves f's installation package to the boot drive, like the last upgrade did.
func keep(t *testing.T, f *fake, usb string) {
	if err := save(writeTemp(t, f.file), f.signed()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(usb, keepDir, keepPkg)); err != nil {
		t.Fatal(err)
	}
}

func writeTemp(t *testing.T, b []byte) string {
	p := filepath.Join(t.TempDir(), "pkg")
	if err := os.WriteFile(p, b, 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestBootInstallsSaved(t *testing.T) {
	f := newFake(t)
	dir := installed(t) // back to the old version on the USB stick after a reboot
	usb, _ := liveEnv(t, dir, false, true)
	keep(t, f, usb)
	if err := Boot(context.Background(), dir); err != nil {
		t.Fatal(err)
	}
	if got := buildOf(context.Background(), filepath.Join(dir, "yesnas")); got != 42 {
		t.Fatalf("build %d after boot", got)
	}
	// needed again at the next boot; must not be deleted
	if _, err := os.Stat(filepath.Join(usb, keepDir, keepPkg)); err != nil {
		t.Fatal("saved package removed")
	}
}

func TestBootRemovesOlderSaved(t *testing.T) {
	f := newFake(t)
	dir := t.TempDir()
	program(t, dir, "50")
	usb, _ := liveEnv(t, dir, true, true)
	keep(t, f, usb)
	if err := Boot(context.Background(), dir); err != nil {
		t.Fatal(err)
	}
	if got := buildOf(context.Background(), filepath.Join(dir, "yesnas")); got != 50 {
		t.Fatalf("build %d", got)
	}
	if _, err := os.Stat(filepath.Join(usb, keepDir, keepPkg)); err == nil {
		t.Fatal("older package kept")
	}
}

func TestBootRemovesBadSaved(t *testing.T) {
	f := newFake(t)
	dir := installed(t)
	usb, _ := liveEnv(t, dir, false, true)
	keep(t, f, usb)
	_ = os.WriteFile(filepath.Join(usb, keepDir, keepPkg), pkg(t, "43", ""), 0o644) // tampered with
	if err := Boot(context.Background(), dir); err == nil {
		t.Fatal("bad package accepted")
	}
	if got := read(t, filepath.Join(dir, "yesnas")); got != "old yesnas" {
		t.Fatalf("program changed: %q", got)
	}
	if _, err := os.Stat(filepath.Join(usb, keepDir, keepInfo)); err == nil {
		t.Fatal("bad package kept")
	}
}

func TestBootPrefersNewerImage(t *testing.T) {
	newFake(t)
	dir := t.TempDir()
	program(t, dir, "42") // the old program left in the storage pool
	liveEnv(t, dir, true, false)
	img := filepath.Join(filepath.Dir(filepath.Dir(images)), "filesystem.squashfs", "lib")
	program(t, img, "60") // the one in the new USB stick image
	if err := Boot(context.Background(), dir); err != nil {
		t.Fatal(err)
	}
	if got := buildOf(context.Background(), filepath.Join(dir, "yesnas")); got != 60 {
		t.Fatalf("build %d", got)
	}
	if got := read(t, filepath.Join(dir, "yesnas-helper")); got != "helper 60" {
		t.Fatalf("helper %q", got)
	}
}

package netfs

import (
	"slices"
	"strings"
	"testing"
)

func TestBrowse(t *testing.T) {
	if got := parseShares("Disk|share|\nIPC|IPC$|x\nDisk|C$|Admin\nPrinter|hp|\nDisk|My Café ü|Notes\nSMB1 disabled\n"); !slices.Equal(got, []string{"share", "My Café ü"}) {
		t.Error(got)
	}
	if got := parseExports("/volume1/data 192.168.1.0/24,10.0.0.1\n/srv/my files  *\n/ *\n"); !slices.Equal(got, []string{"volume1/data", "srv/my files"}) {
		t.Error(got)
	}
	x := &saved{Mount: Mount{Kind: "smb", Host: "nas", Path: "/"}}
	if x.valid(false) != nil || x.check(false) == nil {
		t.Error("a path may be empty when choosing a share, but not when connecting")
	}
}

func TestParseList(t *testing.T) {
	dirs, files := parseList("Ca fé/\n.git/\na b.txt\n.DS_Store\n\nMovies ü/\r\n")
	// hidden names are kept: the picker shows them on request
	if strings.Join(dirs, "|") != "Ca fé|.git|Movies ü" || strings.Join(files, "|") != "a b.txt|.DS_Store" {
		t.Error(dirs, files)
	}
	if !hidden(".git") || !hidden("~~zz 请勿修改-YesNAS 防勒索.xlsx") || hidden("a b.txt") {
		t.Error("hidden")
	}
}

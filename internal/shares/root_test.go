package shares

import "testing"

func TestCheckRoot(t *testing.T) {
	for dir, ok := range map[string]bool{"home/dj": true, "srv/media": true, "": false, "etc": false, "etc/samba": false, "var/lib": false, "home/.ssh": false, "../x": false,
		"root": false, "root/x": false, "usr/local": false, "lib64": false, "sbin": false, "bin": false, "tmp/x": false} {
		if err := checkPlace(Root, dir); (err == nil) != ok {
			t.Errorf("%q: %v", dir, err)
		}
	}
}

func TestCheckRootOwn(t *testing.T) {
	own := []string{"/home/yesnas", "/opt/yesnas/bin/", ""}
	for dir, ok := range map[string]bool{"home/dj": true, "home/yesnas2": true, "srv/media": true, "opt/other": true,
		"home": false, "home/yesnas": false, "home/yesnas/docker": false, "opt": false, "opt/yesnas": false, "opt/yesnas/bin/x": false} {
		if err := CheckRoot(dir, own...); (err == nil) != ok {
			t.Errorf("%q: %v", dir, err)
		}
	}
	if err := CheckRootFolder("srv/no-such-folder-yesnas", 1000); err == nil {
		t.Error("missing folder allowed")
	}
}

func TestCheckHost(t *testing.T) {
	for h, ok := range map[string]bool{"192.168.1.20": true, "192.168.1.0/24": true, "10.0.0.0/16": true, "fd00::1": true, "fd00:1:2::/48": true, "2001:db8::/64": true,
		"0.0.0.0/0": false, "::/0": false, "*": false, "10.0.0.0/8": false, "172.16.0.0/12": false, "2001:db8::/32": false, "::ffff:0.0.0.0/96": false, "::ffff:10.1.0.0/112": true,
		"0.0.0.0": false, "::": false, "fe80::1%eth0": false, "nas.local": false, "": false} {
		if err := CheckHost(h); (err == nil) != ok {
			t.Errorf("%q: %v", h, err)
		}
	}
}

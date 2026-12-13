package shares

import "testing"

func TestCheckRoot(t *testing.T) {
	for dir, ok := range map[string]bool{"home/dj": true, "srv/media": true, "": false, "etc": false, "etc/samba": false, "var/lib": false, "home/.ssh": false, "../x": false} {
		if err := checkPlace(Root, dir); (err == nil) != ok {
			t.Errorf("%q: %v", dir, err)
		}
	}
}

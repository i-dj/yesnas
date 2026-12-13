package storage

import "testing"

func TestPoolName(t *testing.T) {
	for _, c := range []struct{ lang, in, want string }{
		{"zh", "System drive", "系统盘"},
		{"en", "系统盘", "System drive"},
		{"en", "系统盘 2", "System drive 2"},
		{"zh", "System drive 2", "系统盘 2"},
		{"en", "Photos", "Photos"},
		{"zh", "BTRFS partition", "BTRFS 分区"},
	} {
		if got := poolName(c.lang, c.in); got != c.want {
			t.Errorf("poolName(%q, %q) = %q, want %q", c.lang, c.in, got, c.want)
		}
	}
}

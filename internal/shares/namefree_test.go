package shares

import "testing"

func TestNameFree(t *testing.T) {
	for name, ok := range map[string]bool{
		"root":       false, // system account
		"sudo":       false, // reserved name
		"Sudo":       false,
		"nas-3":      false, // format of numbered accounts
		"www-data":   false, // account already in the system
		"zqxfamily7": true,
	} {
		if got := NameFree(name, 0) == nil; got != ok {
			t.Errorf("%s: got %v, want %v", name, got, ok)
		}
	}
}

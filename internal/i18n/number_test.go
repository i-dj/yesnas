package i18n

import "testing"

func TestThousands(t *testing.T) {
	for n, want := range map[int]string{0: "0", 999: "999", 17624: "17,624", 1234567: "1,234,567"} {
		if got := Thousands(n); got != want {
			t.Errorf("Thousands(%d) = %q, want %q", n, got, want)
		}
	}
	if got := T(Zh, Thousands(17624)+" items left"); got != "剩余 17,624 项" {
		t.Errorf("items left = %q", got)
	}
}

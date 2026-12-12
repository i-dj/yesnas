package admin

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

func TestOutsideScript(t *testing.T) {
	s, err := outsideScript(true, []int{443, 80, 443})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(s, "add element inet yesnas open { 443, 80 }") || !strings.Contains(s, "meta l4proto { tcp, udp } drop") {
		t.Fatal(s)
	}
	off, _ := outsideScript(false, nil)
	if strings.Contains(off, "add rule") || strings.Contains(off, "add element inet yesnas open") {
		t.Fatal(off)
	}
	if _, err := outsideScript(true, []int{0}); err == nil {
		t.Fatal("port 0")
	}
	// install them for real in an empty network namespace and confirm nft accepts the rules
	if os.Getenv("NFT_NS") == "" {
		return
	}
	cmd := exec.Command("unshare", "-rn", "sh", "-c", "nft -f - && nft -f \"$0\" && nft list chain inet yesnas outside", writeTemp(t, s))
	cmd.Stdin = strings.NewReader(table)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	t.Log(string(out))
}

func writeTemp(t *testing.T, s string) string {
	p := t.TempDir() + "/rules.nft"
	if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

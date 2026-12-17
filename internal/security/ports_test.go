package security

import (
	"encoding/json"
	"testing"
)

func TestParseDockerPorts(t *testing.T) {
	got := parseDockerPorts("openspeedtest\t8080/tcp, 0.0.0.0:9000->3000/tcp, [::]:9000->3000/tcp, 0.0.0.0:9001->3001/tcp\nyesnas-postgres\t127.0.0.1:5433->5432/tcp\nmdns\t\n")
	if len(got) != 2 || got[0].Port != 9000 || got[1].Port != 9001 || got[0].Name != "openspeedtest" {
		t.Fatalf("got %+v", got)
	}
}

// With no website in use the list must be [] and not null, or the network settings page can't open.
func TestWebPorts(t *testing.T) {
	for want, open := range map[string]map[string]bool{
		"[]":       {"22": true},
		"[443]":    {"443": true, "8088": true},
		"[80,443]": {"80": true, "443": true},
	} {
		if b, _ := json.Marshal(webPorts(open)); string(b) != want {
			t.Errorf("webPorts(%v) = %s, want %s", open, b, want)
		}
	}
}

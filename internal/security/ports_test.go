package security

import "testing"

func TestParseDockerPorts(t *testing.T) {
	got := parseDockerPorts("openspeedtest\t8080/tcp, 0.0.0.0:9000->3000/tcp, [::]:9000->3000/tcp, 0.0.0.0:9001->3001/tcp\nyesnas-postgres\t127.0.0.1:5433->5432/tcp\nmdns\t\n")
	if len(got) != 2 || got[0].Port != 9000 || got[1].Port != 9001 || got[0].Name != "openspeedtest" {
		t.Fatalf("got %+v", got)
	}
}

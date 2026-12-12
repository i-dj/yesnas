package containers

import (
	"encoding/json"
	"io"
	"strings"
	"testing"
)

func TestDemux(t *testing.T) {
	frame := func(s string) string { return "\x01\x00\x00\x00\x00\x00\x00" + string(rune(len(s))) + s }
	got, err := io.ReadAll(&demux{r: strings.NewReader(frame("hello ") + frame("") + frame("world\n"))})
	if err != nil || string(got) != "hello world\n" {
		t.Fatalf("%q %v", got, err)
	}
}

func TestParseLine(t *testing.T) {
	l := parseLine("2026-12-07T04:00:00.5Z \x1b[31mred\x1b[0m text\r")
	if l.S != "red text" || l.T%1000 != 500 {
		t.Fatalf("%+v", l)
	}
}

func TestContainerHidesEnvValues(t *testing.T) {
	var raw inspected
	err := json.Unmarshal([]byte(`{"Id":"x","Name":"/db","State":{"Status":"running"},
		"Config":{"Env":["B_PASSWORD=secret","A=1"]},
		"NetworkSettings":{"Ports":{"5432/tcp":[{"HostIp":"127.0.0.1","HostPort":"5433"}],
			"80/tcp":[{"HostIp":"0.0.0.0","HostPort":"81"},{"HostIp":"::","HostPort":"81"}],"9/udp":null}}}`), &raw)
	if err != nil {
		t.Fatal(err)
	}
	c := raw.container()
	out, _ := json.Marshal(c)
	if strings.Contains(string(out), "secret") || strings.Join(c.Env, ",") != "A,B_PASSWORD" {
		t.Errorf("env = %s", out)
	}
	if c.Name != "db" || len(c.Ports) != 2 || c.Ports[0] != (Port{81, 80, "tcp", false}) || !c.Ports[1].Local {
		t.Errorf("ports = %+v", c.Ports)
	}
}

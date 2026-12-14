package system

import (
	"path/filepath"
	"testing"
	"time"

	"yesnas/internal/events"
)

type note struct {
	at    int64
	level events.Level
	msg   string
}

type notes struct{ list []note }

func (n *notes) Record(level events.Level, _, msg string) {
	n.list = append(n.list, note{0, level, msg})
}
func (n *notes) RecordAt(t int64, level events.Level, _, msg string) {
	n.list = append(n.list, note{t, level, msg})
}

func TestLastStop(t *testing.T) {
	min := time.Minute.Milliseconds()
	for _, c := range []struct {
		name string
		p    power
		want string
	}{
		{"power cut", power{Beat: 100 * min}, "The NAS stopped without shutting down. It may have lost power, crashed or been forced off"},
		{"command line restart", power{Beat: 100 * min, Clean: "reboot", At: 100 * min}, "NAS restarted"},
		{"power button", power{Beat: 100 * min, Clean: "poweroff", At: 100 * min}, "NAS shut down"},
		{"asked on the web page", power{Beat: 100 * min, Clean: "reboot", At: 100 * min, Asked: 99 * min}, ""},
		{"asked long before", power{Beat: 100 * min, Clean: "poweroff", At: 100 * min, Asked: 50 * min}, "NAS shut down"},
		{"never ran", power{}, ""},
	} {
		n := &notes{}
		s := &Service{rec: n}
		s.lastStop(c.p)
		got := ""
		if len(n.list) == 1 {
			got = n.list[0].msg
		}
		if got != c.want || len(n.list) > 1 {
			t.Errorf("%s: %+v", c.name, n.list)
		}
	}
}

func TestStopKind(t *testing.T) {
	if stopKind("123 reboot.target start waiting\n") != "reboot" || stopKind("9 poweroff.target start waiting\n") != "poweroff" || stopKind("") != "poweroff" {
		t.Error("stop kind")
	}
}

func TestPowerFile(t *testing.T) {
	s := &Service{Power: filepath.Join(t.TempDir(), "power.json")}
	s.writePower(power{Beat: 5, Clean: "reboot", At: 6})
	p, ok := s.readPower()
	if !ok || p.Beat != 5 || p.Clean != "reboot" || p.At != 6 {
		t.Errorf("read back %+v %v", p, ok)
	}
}

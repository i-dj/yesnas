package advisor

import (
	"strings"
	"testing"
)

func TestRules(t *testing.T) {
	facts := map[string]any{
		"this_week":  map[string]any{"online_hours": 168.0, "cpu_avg_percent": 41.2, "temp_max": 97.2, "hours_over_90_degrees": 7.1},
		"pools":      []map[string]any{{"name": "Pool 1", "size": "4000 GB", "free": "3940 GB", "degraded": false}},
		"disks":      []map[string]any{{"bay": 1, "health_score": 99}, {"bay": 2, "health_score": 98}},
		"backups":    []map[string]any{{"name": "Backup test", "recent_runs": 16, "recent_failures": 0}},
		"containers": []map[string]any{{"name": "wanmory-mdns-1", "state": "restarting", "restarts": 7, "reason": "network card not found"}, {"name": "ok", "state": "running", "restarts": 9}, {"name": "x", "state": "exited", "exit_code": 0}},
		"problems":   []map[string]any{{"level": "error", "source": "Remote access", "message": "Tailscale account signed out", "times": 2, "last": "12-07 10:00"}, {"level": "error", "source": "Containers", "message": "Install failed (details)", "times": 1}},
	}
	w := rules(facts, 1)
	var got []string
	for _, p := range w.Points {
		got = append(got, p.Level+" "+p.Title+": "+p.Text)
	}
	t.Log(w.Title, "|", w.Summary, "\n", strings.Join(got, "\n"))
	if w.Title != "Processor overheating, needs attention" || len(w.Points) != 4 || w.Points[3].Level != "ok" || !strings.Contains(w.Points[3].Text, "All 2 drives are healthy") {
		t.Error(w.Title, got)
	}
	if e := rules(map[string]any{}, 1); e.Title != "Everything is fine" || len(e.Points) != 1 {
		t.Error(e)
	}
}

func TestBrief(t *testing.T) {
	if got := brief("Couldn't install privatebin: no access. (s6-svscan: x)"); got != "Couldn't install privatebin: no access" {
		t.Error(got)
	}
	if got := brief("Install failed\uff08details\uff09"); got != "Install failed" { // full-width parenthesis
		t.Error(got)
	}
}

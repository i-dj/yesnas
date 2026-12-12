package containers

import (
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestExplainRenamed(t *testing.T) {
	logs := []string{
		`WARN Retired environment variable is set and no longer used env=JWT_SECRET`,
		`ERROR Failed to run Arcane error="legacy environment variables are no longer read:\nrename APP_URL to ARCANE_APP_URL\nrename ENCRYPTION_KEY to ARCANE_ENCRYPTION_KEY"`,
	}
	got := explain(1, false, "", append(logs, logs...), []string{"APP_URL", "ENCRYPTION_KEY", "JWT_SECRET", "PATH"})
	want := []Fix{{"APP_URL", "ARCANE_APP_URL"}, {"ENCRYPTION_KEY", "ARCANE_ENCRYPTION_KEY"}}
	if !reflect.DeepEqual(got.Fixes, want) {
		t.Fatalf("%+v", got)
	}
	if got := explain(1, false, "", logs, []string{"ARCANE_APP_URL"}); len(got.Fixes) != 0 {
		t.Fatalf("not in use: %+v", got)
	}
	if got := explain(1, false, "", []string{"ok", "open /data/x: permission denied", "bye"}, nil); !strings.Contains(got.Reason, "permission") || got.Lines[0] != "open /data/x: permission denied" {
		t.Fatalf("%+v", got)
	}
	if got := explain(3, false, "", nil, nil); got.Reason == "" || len(got.Lines) != 0 {
		t.Fatalf("%+v", got)
	}
}

func TestRewrite(t *testing.T) {
	fix := []Fix{{"APP_URL", "NEW_URL"}}
	for in, want := range map[string]string{
		"    environment:\n      - APP_URL=http://x?APP_URL=1 # c\n      - MY_APP_URL=2\n": "    environment:\n      - NEW_URL=http://x?APP_URL=1 # c\n      - MY_APP_URL=2\n",
		"      - \"APP_URL=a\"\n":                "      - \"NEW_URL=a\"\n",
		"      APP_URL: ${APP_URL}\r\n":          "      NEW_URL: ${APP_URL}\r\n",
		"      'APP_URL': x":                     "      'NEW_URL': x",
		"      - APP_URL\n":                      "",
		"      # - APP_URL=1\n":                  "",
		"      - APP_URL=1\n      - APP_URL=2\n": "",
		"":                                       "",
	} {
		got, err := rewrite(in, fix)
		if got != want || (err != nil) != (want == "") {
			t.Errorf("%q → %q %v", in, got, err)
		}
	}
	if _, err := rewrite("  A.*: x", []Fix{{"A.*", "B"}}); err == nil {
		t.Error("pattern accepted")
	}
}

func TestJudge(t *testing.T) {
	now := time.Now()
	ran := func(d time.Duration) int64 { return now.Add(-d).UnixMilli() }
	for _, x := range []struct {
		name   string
		c      Container
		waited time.Duration
		want   health
	}{
		{"just started", Container{State: "running", StartedAt: ran(time.Second)}, time.Second, waiting},
		{"steady", Container{State: "running", StartedAt: ran(11 * time.Second)}, 11 * time.Second, fine},
		{"checking", Container{State: "running", Health: "starting", StartedAt: ran(2 * time.Minute)}, 2 * time.Minute, waiting},
		{"never healthy", Container{State: "running", Health: "unhealthy", StartedAt: ran(4 * time.Minute)}, 4 * time.Minute, broken},
		{"waits for database", Container{State: "restarting", Restart: "always", ExitCode: 1, restarts: 3}, 5 * time.Second, waiting},
		{"loops", Container{State: "restarting", Restart: "always", ExitCode: 1, restarts: 9}, 30 * time.Second, broken},
		{"done", Container{State: "exited", Restart: "no"}, time.Second, fine},
		{"failed once", Container{State: "exited", Restart: "no", ExitCode: 2}, time.Second, broken},
		{"never started", Container{State: "created"}, 2 * time.Minute, broken},
	} {
		if got := judge(x.c, x.waited, now); got != x.want {
			t.Errorf("%s: %v", x.name, got)
		}
	}
}

func TestSplit(t *testing.T) {
	for in, want := range map[string][2]string{"a/b:1": {"a/b", "1"}, "host:5000/a": {"host:5000/a", "latest"}, "x": {"x", "latest"}} {
		if r, tag := split(in); r != want[0] || tag != want[1] {
			t.Error(in, r, tag)
		}
	}
}

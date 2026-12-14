package containers

import (
	"bufio"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"

	slow "yesnas/internal/steady"
)

// Fix is an environment variable the log explicitly says to rename; only the name changes, the value stays.
type Fix struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// Trouble is why a container fails to start.
type Trouble struct {
	Reason string   `json:"reason"` // one-sentence explanation
	Lines  []string `json:"lines"`  // the few most critical lines in the log
	Fixes  []Fix    `json:"fixes"`
	Dirs   []string `json:"dirs"` // folders with wrong ownership that can be repaired
	owner  owner
	denied bool
}

// text is the explanation written into the log and the deployment result.
func (t Trouble) text() string {
	if len(t.Fixes) > 0 || len(t.Lines) == 0 {
		return t.Reason
	}
	return fmt.Sprintf("%s (%s)", t.Reason, t.Lines[0])
}

const (
	envName  = `["'\x60]?([A-Z][A-Z0-9_]{2,})["'\x60]?`
	maxFixes = 20
	denied   = "No permission to read or write files. Check the mounted folders and user settings."
)

var (
	renames = []*regexp.Regexp{
		regexp.MustCompile(`\b[Rr]ename ` + envName + ` to ` + envName),
		regexp.MustCompile(envName + ` (?:has been |was |is |is now )?renamed to ` + envName),
		regexp.MustCompile(envName + ` is no longer supported[,;.]? (?:[Pp]lease )?[Uu]se ` + envName),
	}
	wrong = regexp.MustCompile(`(?i)\b(error|fatal|panic|fail(ed|ure)?|exception|denied|invalid|cannot|unable)\b`)
	// common causes; earlier ones take priority
	known = []struct {
		match  *regexp.Regexp
		reason string
	}{
		{regexp.MustCompile(`(?i)database files are incompatible|initialized by PostgreSQL version`), "The data was created by an older database version that the new one can't open directly. Switch back to the original major version."},
		{regexp.MustCompile(`(?i)no space left on device`), "The disk is full"},
		{regexp.MustCompile(`(?i)exec format error`), "This image doesn't support this NAS's processor"},
		{regexp.MustCompile(`(?i)address already in use|port is already allocated`), "The port is already used by another program"},
		{regexp.MustCompile(`(?i)permission denied|EACCES|operation not permitted`), denied},
		{regexp.MustCompile(`(?i)setsockopt: no such device|no such network interface`), "Couldn't find the network adapter, most likely because it changed when a VM started or stopped"},
		{regexp.MustCompile(`(?i)connection refused|ECONNREFUSED|no such host|could not translate host name`), "Couldn't connect to a service it depends on"},
	}
)

// renamed finds environment variables that the log asks to rename and that the container really still uses under the old name.
func renamed(lines, env []string) []Fix {
	out := []Fix{}
	for _, l := range lines {
		for _, re := range renames {
			for _, m := range re.FindAllStringSubmatch(l, maxFixes) {
				f := Fix{m[1], m[2]}
				taken := slices.ContainsFunc(out, func(o Fix) bool { return o.From == f.From || o.To == f.To })
				if f.From != f.To && !taken && len(out) < maxFixes && slices.Contains(env, f.From) && !slices.Contains(env, f.To) {
					out = append(out, f)
				}
			}
		}
	}
	return out
}

// explain finds the cause from the log at exit.
func explain(code int, oom bool, startErr string, logs, env []string) Trouble {
	var lines []string
	for _, l := range logs {
		// some programs write a multi-line error on one line
		for _, x := range strings.Split(strings.ReplaceAll(l, `\n`, "\n"), "\n") {
			if x = strings.TrimSpace(x); x != "" {
				lines = append(lines, x)
			}
		}
	}
	t := Trouble{Fixes: renamed(lines, env), Lines: []string{}, Dirs: []string{}}
	short := func(s string) string {
		if r := []rune(s); len(r) > 300 {
			return string(r[:300]) + "…"
		}
		return s
	}
	if startErr != "" {
		lines = append(lines, startErr)
	}
	// the last error and what follows it
	at := max(0, len(lines)-1)
	for i := len(lines) - 1; i >= 0; i-- {
		if wrong.MatchString(lines[i]) {
			at = i
			break
		}
	}
	for _, l := range lines[at:min(len(lines), at+4)] {
		t.Lines = append(t.Lines, short(l))
	}
	if len(t.Fixes) > 0 {
		var names []string
		for _, f := range t.Fixes {
			names = append(names, fmt.Sprintf("%s → %s", f.From, f.To))
		}
		t.Reason = "The new version renamed settings: " + strings.Join(names, ", ")
		return t
	}
	if oom {
		t.Reason = "Ran out of memory and was stopped by the system"
		return t
	}
	tail := strings.Join(lines[max(0, len(lines)-30):], "\n")
	for _, k := range known {
		if k.match.MatchString(tail) {
			t.Reason, t.denied = k.reason, k.reason == denied
			return t
		}
	}
	t.Reason = fmt.Sprintf("The program exited on its own after starting (code %d)", code)
	return t
}

// diagnose examines a container that fails to start.
func (s *Service) diagnose(ctx context.Context, id string) (Trouble, error) {
	var c struct {
		State struct {
			Status, Error string
			ExitCode      int
			OOMKilled     bool
			Health        *struct {
				Status string
				Log    []struct{ Output string }
			}
		}
		Config struct {
			Tty  bool
			User string
		}
	}
	var raw inspected
	if err := s.docker.get(ctx, "/containers/"+id+"/json", nil, &c); err != nil {
		return Trouble{}, err
	}
	if err := s.docker.get(ctx, "/containers/"+id+"/json", nil, &raw); err != nil {
		return Trouble{}, err
	}
	if h := c.State.Health; h != nil && c.State.Status == "running" && h.Status == "unhealthy" {
		t := Trouble{Reason: "The program is running but failed its health check", Lines: []string{}, Fixes: []Fix{}, Dirs: []string{}}
		if n := len(h.Log); n > 0 {
			if out := []rune(strings.TrimSpace(h.Log[n-1].Output)); len(out) > 0 {
				t.Lines = append(t.Lines, string(out[:min(len(out), 300)]))
			}
		}
		return t, nil
	}
	logs, err := s.docker.tail(ctx, id, c.Config.Tty)
	if err != nil {
		return Trouble{}, err
	}
	t := explain(c.State.ExitCode, c.State.OOMKilled, c.State.Error, logs, raw.container().Env)
	if t.denied {
		s.perms(ctx, id, c.Config.User, &t)
	}
	return t, nil
}

// tail is the most recent stretch of the log.
func (d *Docker) tail(ctx context.Context, id string, tty bool) (out []string, err error) {
	body, err := d.do(ctx, http.MethodGet, "/containers/"+id+"/logs", url.Values{"stdout": {"1"}, "stderr": {"1"}, "timestamps": {"1"}, "tail": {"60"}})
	if err != nil {
		return nil, err
	}
	defer body.Close()
	var r io.Reader = body
	if !tty {
		r = &demux{r: bufio.NewReader(body)}
	}
	sc := bufio.NewScanner(r)
	sc.Buffer(nil, 1<<20)
	for sc.Scan() {
		out = append(out, parseLine(sc.Text()).S)
	}
	return out, sc.Err()
}

var validEnvName = regexp.MustCompile(`^[A-Z][A-Z0-9_]{2,}$`)

// rewrite renames an environment variable in a Compose file and doesn't touch a single other character.
// When it can't be found or appears in more than one place, don't guess; leave it to the user to change.
func rewrite(yaml string, fixes []Fix) (string, error) {
	if len(fixes) == 0 || len(fixes) > maxFixes {
		return "", errors.New("Nothing to change")
	}
	for _, f := range fixes {
		if !validEnvName.MatchString(f.From) || !validEnvName.MatchString(f.To) {
			return "", errors.New("Invalid request")
		}
		// - NAME=value, - "NAME=value" or NAME: value
		at := regexp.MustCompile(`(?m)^([ \t]+(?:-[ \t]+["']?|["']?))` + f.From + `(=|["']?[ \t]*:(?:[ \t]|\r?$))`)
		if n := len(at.FindAllString(yaml, -1)); n != 1 {
			return "", fmt.Errorf("Found %d occurrences of %s in the Compose file. Change it to %s manually.", n, f.From, f.To)
		}
		yaml = at.ReplaceAllString(yaml, "${1}"+f.To+"${2}")
	}
	return yaml, nil
}

// fixProject fixes the Compose file and then deploys; pull means upgrade again after rolling back to the old version.
func (s *Service) fixProject(ctx context.Context, name string, fixes []Fix, pull bool) error {
	p, err := s.project(name)
	if err != nil {
		return err
	}
	if p.Reason != "" {
		return errors.New(p.Reason)
	}
	old, err := slow.ReadFile(p.File)
	if err != nil {
		return err
	}
	yaml, err := rewrite(string(old), fixes)
	if err != nil {
		return err
	}
	return s.deploy(ctx, name, yaml, pull)
}

// fixContainer renames the environment variable of a standalone container and rebuilds.
func (s *Service) fixContainer(ctx context.Context, c Container, fixes []Fix) error {
	if err := s.dependents(ctx, c); err != nil {
		return err
	}
	s.editing.Lock()
	defer s.editing.Unlock()
	d, err := s.docker.inspect(ctx, c.ID)
	if err != nil {
		return err
	}
	f := d.form()
	for _, x := range fixes {
		i := slices.IndexFunc(f.Env, func(e string) bool { return strings.HasPrefix(e, x.From+"=") })
		if i < 0 || !validEnvName.MatchString(x.To) {
			return errors.New("Couldn't find environment variable " + x.From)
		}
		f.Env[i] = x.To + strings.TrimPrefix(f.Env[i], x.From)
	}
	conf := d.spec()
	f.apply(conf, d.form())
	if err := s.vet(ctx, c.Name, conf); err != nil {
		return err
	}
	return s.docker.swap(ctx, d, cmp.Or(f.Name, c.Name), conf, true, true)
}

// Why is the reason the container named name has a problem, in one sentence; empty if not found.
func (s *Service) Why(ctx context.Context, name string) string {
	for _, c := range *s.current.Load() {
		if c.Name == name {
			if t, err := s.diagnose(ctx, c.ID); err == nil {
				return t.Reason
			}
			return ""
		}
	}
	return ""
}

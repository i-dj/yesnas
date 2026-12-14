package security

import (
	"cmp"
	"context"
	"fmt"
	"log/slog"
	"maps"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"yesnas/internal/events"
	"yesnas/internal/storage"
)

const (
	scanEvery = 10 * time.Minute
	maxAlerts = 50
)

// same as the intrusion monitoring result in the root component
type Snapshot struct {
	Files    map[string]string `json:"files"`
	Accounts []Account         `json:"accounts"`
	Ports    []Port            `json:"ports"`
	Procs    []Proc            `json:"procs"`
	Own      map[string]bool   `json:"own"` // files changed by YesNAS itself
}

type Account struct {
	Name  string `json:"name"`
	UID   int    `json:"uid"`
	Login bool   `json:"login"`
	Admin bool   `json:"admin"`
	Ours  bool   `json:"ours,omitempty"`
}

type Port struct {
	Proto string `json:"proto"`
	Addr  string `json:"addr"`
	Port  int    `json:"port"`
	Proc  string `json:"proc"`
	Ours  bool   `json:"ours,omitempty"` // opened by YesNAS itself or the services it manages
}

type Proc struct {
	PID  int    `json:"pid"`
	Name string `json:"name"`
	Exe  string `json:"exe"`
	Box  string `json:"box,omitempty"`
	Why  string `json:"why"`
}

// Base is the approved state: from the first check, plus what the user marked as "That was me".
type Base struct {
	Files    map[string]string  `json:"files"`
	Accounts map[string]Account `json:"accounts"`
	Ports    map[string]bool    `json:"ports"`
	Procs    map[string]bool    `json:"procs"`
}

// Alert is a change found by intrusion monitoring, waiting for the user to confirm.
type Alert struct {
	ID      string `json:"id"`
	Kind    string `json:"kind"` // file account port proc login
	Key     string `json:"key"`
	Level   string `json:"level"` // info (from system updates), warn, bad
	Title   string `json:"title"`
	Subject string `json:"subject,omitempty"` // which account or file it is about; shown on the second line with the time
	Text    string `json:"text"`
	At      int64  `json:"at"`
	How     string `json:"how,omitempty"`  // for files: new, changed, gone
	Port    int    `json:"port,omitempty"` // port
	Done    int64  `json:"done,omitempty"` // when it was handled, after the user said it was not them
	Undo    string `json:"undo,omitempty"` // ID needed to undo
	PIDs    []int  `json:"pids,omitempty"` // programs that were paused
}

// name is the name recorded in the log
func (a Alert) name() string { return strings.TrimSpace(a.Title + " " + a.Subject) }

// port is the newly opened port; old-version alerts did not record it separately, so it is read from the title.
func (a Alert) port() int {
	if a.Port > 0 {
		return a.Port
	}
	return atoi(a.Title[strings.LastIndex(a.Title, " ")+1:])
}

// ip is the address of the unfamiliar login
func (a Alert) ip() string {
	ip, _, _ := strings.Cut(a.Text, ". ")
	return ip
}

func (a Alert) how() string {
	switch {
	case a.Kind != "file":
		return ""
	case strings.HasSuffix(a.Title, " added"):
		return "new"
	case strings.HasSuffix(a.Title, " deleted"):
		return "gone"
	}
	return "changed"
}

func atoi(s string) int { n, _ := strconv.Atoi(s); return n }
func itoa(n int) string { return strconv.Itoa(n) }

// line is the one-sentence summary written to the log and push notification
func (a Alert) line() string {
	t := a.Title
	if a.Subject != "" {
		t += " " + a.Subject
	}
	return t + ": " + a.Text
}

// portKey identifies a port: ports assigned randomly by the system (such as NFS helper services) change on every boot, so only the program is used.
func portKey(p Port) string {
	if p.Port >= 32768 {
		return p.Proc + ":*"
	}
	return p.Proc + ":" + strconv.Itoa(p.Port)
}

func procKey(p Proc) string { return p.Box + ":" + p.Exe }

func newBase(x *Snapshot) *Base {
	b := &Base{Files: maps.Clone(x.Files), Accounts: map[string]Account{}, Ports: map[string]bool{}, Procs: map[string]bool{}}
	if b.Files == nil {
		b.Files = map[string]string{}
	}
	for _, a := range x.Accounts {
		b.Accounts[a.Name] = a
	}
	for _, p := range x.Ports {
		b.Ports[portKey(p)] = true
	}
	return b
}

// what explains what a key file is for.
func what(p string) (string, string) {
	switch {
	case strings.HasPrefix(p, "/etc/sudoers"):
		return "Admin privilege settings", "Controls who can get full privileges with sudo"
	case strings.HasPrefix(p, "/etc/ssh/"):
		return "SSH settings", "Controls who can sign in remotely, and how"
	case strings.Contains(p, "authorized_keys"):
		return "SSH keys", "Anyone with a key listed here can sign in without a password"
	case strings.Contains(p, "cron"):
		return "Scheduled tasks", "Malware often uses these to start itself on a schedule"
	case p == "/etc/ld.so.preload":
		return "Preloaded libraries", "Every program loads it at startup. Normal systems rarely use it; malware often hides here"
	case p == "/etc/rc.local" || strings.HasPrefix(p, "/etc/systemd/"):
		return "System services", "May run at startup or when called"
	case strings.HasPrefix(p, "/etc/pam.d/"):
		return "Login authentication settings", "Changes here could let someone sign in without a password"
	}
	return "Critical file", ""
}

// diff compares the approved state with the present and lists new changes. seen holds the new ports from last time: a port counts only if seen twice in a row.
func diff(b *Base, x *Snapshot, seen map[string]bool) []Alert {
	var out []Alert
	paths := slices.Sorted(maps.Keys(b.Files))
	for p := range x.Files {
		if _, ok := b.Files[p]; !ok {
			paths = append(paths, p)
		}
	}
	for _, p := range paths {
		old, had := b.Files[p]
		now, has := x.Files[p]
		if old == now && had == has || x.Own[p] || has && pristine(p) {
			continue
		}
		name, why := what(p)
		level := "warn"
		if p == "/etc/ld.so.preload" && has {
			level = "bad"
		}
		verb := " changed"
		if !had {
			verb = " added"
		} else if !has {
			verb = " deleted"
		}
		a := Alert{Kind: "file", Key: p, Level: level, Title: name + verb, Text: strings.TrimSpace(p + ". " + why)}
		if pkg := fromUpdate(p); has && pkg != "" && level != "bad" {
			// installed by a system update: say which package, and do not treat it as a suspicious change
			a.Level, a.Text = "info", fmt.Sprintf("From a system update (%s). %s", pkg, p)
		}
		out = append(out, a)
	}
	for _, a := range x.Accounts {
		old, ok := b.Accounts[a.Name]
		switch {
		case a.UID == 0 && a.Name != "root" && (!ok || old.UID != 0):
			out = append(out, Alert{Kind: "account", Key: a.Name, Level: "bad", Title: a.Name + " has the same privileges as root", Text: "An account with UID 0 can do anything. Normally only root has it"})
		case !ok && a.Login && !a.Ours: // an account with SSH enabled on the Users page was added by the user, no alert needed
			out = append(out, Alert{Kind: "account", Key: a.Name, Level: "warn", Title: "New login account detected", Subject: a.Name, Text: "If you didn't authorize it, disable the account and check the activity log."})
		case a.Admin && (!ok || !old.Admin) && !a.Ours: // an admin made on the Users page is YesNAS's own account, no alert needed
			out = append(out, Alert{Kind: "account", Key: a.Name, Level: "warn", Title: a.Name + " became an admin", Text: "Added to the sudo group and can get full privileges"})
		}
	}
	for _, p := range x.Ports {
		k := portKey(p)
		if b.Ports[k] || p.Ours || p.Proc == "docker-proxy" || !seen[k] {
			continue // container ports are managed in Apps
		}
		who := p.Proc
		if who == "" {
			who = "An unknown program"
		}
		out = append(out, Alert{Kind: "port", Key: k, Port: p.Port, Level: "warn", Title: fmt.Sprintf("Port %d opened", p.Port), Text: fmt.Sprintf("%s is listening on %s", who, p.Addr)})
	}
	for _, p := range x.Procs {
		if b.Procs[procKey(p)] {
			continue
		}
		where := ""
		if p.Box != "" {
			where = fmt.Sprintf(", in container %s", p.Box)
		}
		out = append(out, Alert{Kind: "proc", Key: procKey(p), Level: "bad", Title: "Suspicious program running: " + filepath.Base(p.Exe), Text: fmt.Sprintf("%s (PID %d%s). %s", p.Exe, p.PID, where, p.Why)})
	}
	return out
}

func scan(ctx context.Context) (*Snapshot, error) {
	var r struct{ Watch *Snapshot }
	if err := storage.AskHelper(ctx, "system/watch", []byte("{}"), &r); err != nil {
		return nil, err
	}
	if r.Watch == nil {
		return nil, fmt.Errorf("The system helper needs an update")
	}
	return r.Watch, nil
}

// monitor checks periodically; the first result is taken as the approved state.
func (s *Service) monitor(ctx context.Context) {
	seen := map[string]bool{}
	for {
		s.mu.Lock()
		on := s.st.Monitor
		s.mu.Unlock()
		if on && storage.HelperReady(ctx) {
			seen = s.scanOnce(ctx, seen)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(scanEvery):
		case <-s.rescan:
		}
	}
}

func (s *Service) scanOnce(ctx context.Context, seen map[string]bool) map[string]bool {
	begin := time.Now().UnixMilli()
	c, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	x, err := scan(c)
	if err != nil {
		slog.Warn("security watch", "err", err)
		return seen
	}
	next := map[string]bool{}
	for _, p := range x.Ports {
		next[portKey(p)] = true
	}
	s.mu.Lock()
	s.last = x
	if s.st.Base == nil {
		s.st.Base = newBase(x)
		s.mu.Unlock()
		s.save(ctx)
		return next
	}
	tidied := s.tidy(x)
	found := diff(s.st.Base, x, seen)
	found = slices.DeleteFunc(found, func(a Alert) bool { return a.Kind == "port" && slices.Contains(s.st.Shut, a.Port) })
	var fresh, again []Alert
	now := time.Now().UnixMilli()
	changed := tidied
	for _, a := range found {
		if i := slices.IndexFunc(s.st.Alerts, func(o Alert) bool {
			return o.Kind == a.Kind && o.Key == a.Key && (o.Title == a.Title || o.Kind == "account" && strings.HasPrefix(o.Title, "New account that can sign in"))
		}); i >= 0 {
			// update existing ones too, e.g. when it is later recognized as coming from a system update; old-version titles are replaced with new ones
			if o := &s.st.Alerts[i]; o.Level != a.Level || o.Text != a.Text || o.Title != a.Title || o.Subject != a.Subject {
				o.Level, o.Text, o.Title, o.Subject, changed = a.Level, a.Text, a.Title, a.Subject, true
			}
			// a restored file was changed again, alert again
			if o := &s.st.Alerts[i]; o.Kind == "file" && o.Done > 0 && o.Done < begin {
				o.At, o.Done, o.Undo, changed = now, 0, "", true
				again = append(again, *o)
			}
			continue
		}
		// alert only once for the same port on IPv4 and IPv6
		if slices.ContainsFunc(fresh, func(o Alert) bool { return o.Kind == a.Kind && o.Key == a.Key && o.Title == a.Title }) {
			continue
		}
		a.ID, a.At = newID(), now
		fresh = append(fresh, a)
	}
	s.st.Alerts = append(s.st.Alerts, fresh...)
	s.st.Alerts = s.st.Alerts[max(0, len(s.st.Alerts)-maxAlerts):]
	s.mu.Unlock()
	if len(fresh) > 0 || changed {
		s.save(ctx)
	}
	s.again(ctx)
	for _, a := range append(fresh, again...) {
		if a.Level == "info" {
			s.rec.Record(events.Info, source, a.line())
			continue
		}
		level := events.Warn
		if a.Level == "bad" {
			level = events.Error
		}
		s.rec.Record(level, source, a.line()+cmp.Or(map[bool]string{false: ". If this wasn't you, check right away"}[strings.HasSuffix(a.Text, ".") && !strings.Contains(a.Text, ". ")], ""))
	}
	return next
}

// accept is the user confirming the change was theirs: it is recorded into the approved state. With id all, everything is confirmed.
func (s *Service) accept(ctx context.Context, id string) {
	s.mu.Lock()
	keep := s.st.Alerts[:0]
	var took []string
	for _, a := range s.st.Alerts {
		if a.ID == id && a.Done > 0 {
			if a.Kind == "account" {
				s.learn(a) // disabled, no need to alert again
			}
		} else if a.ID == id || id == "all" && a.Done == 0 {
			s.learn(a)
			took = append(took, a.Title)
		} else {
			keep = append(keep, a)
		}
	}
	s.st.Alerts = keep
	s.mu.Unlock()
	s.save(ctx)
	switch {
	case len(took) == 1:
		s.rec.Record(events.Info, source, "Marked as expected: "+took[0])
	case len(took) > 1:
		s.rec.Record(events.Info, source, fmt.Sprintf("Marked %d alerts as expected", len(took)))
	}
}

// learn records a change into the approved state; s.mu must be held.
func (s *Service) learn(a Alert) {
	b, x := s.st.Base, s.last
	if b == nil {
		return
	}
	switch a.Kind {
	case "file":
		if x == nil {
			return
		}
		if v, ok := x.Files[a.Key]; ok {
			b.Files[a.Key] = v
		} else {
			delete(b.Files, a.Key)
		}
	case "account":
		if x == nil {
			return
		}
		for _, c := range x.Accounts {
			if c.Name == a.Key {
				b.Accounts[a.Key] = c
			}
		}
	case "port":
		b.Ports[a.Key] = true
	case "proc":
		b.Procs[a.Key] = true
	}
}

// relearn records the current state of these files as approved after YesNAS itself changed system settings.
func (s *Service) relearn(ctx context.Context, prefix string) {
	x, err := scan(ctx)
	if err != nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.last = x
	if s.st.Base == nil {
		return
	}
	for p := range s.st.Base.Files {
		if strings.HasPrefix(p, prefix) {
			delete(s.st.Base.Files, p)
		}
	}
	for p, v := range x.Files {
		if strings.HasPrefix(p, prefix) {
			s.st.Base.Files[p] = v
		}
	}
	s.st.Alerts = slices.DeleteFunc(s.st.Alerts, func(a Alert) bool { return a.Kind == "file" && strings.HasPrefix(a.Key, prefix) })
}

func (s *Service) setMonitor(ctx context.Context, on bool) {
	s.mu.Lock()
	s.st.Monitor = on
	if !on {
		s.st.Base, s.st.Alerts = nil, nil // when reopened, the state at that time is the baseline
	}
	s.mu.Unlock()
	s.save(ctx)
	if on {
		s.rec.Record(events.Info, source, "Turned on intrusion detection")
		select {
		case s.rescan <- struct{}{}:
		default:
		}
	} else {
		s.rec.Record(events.Warn, source, "Turned off intrusion detection")
	}
}

// tidy records what YesNAS changed itself as approved and removes alerts that were wrongly raised before. s.mu must be held.
func (s *Service) tidy(x *Snapshot) bool {
	mine := func(p string) bool {
		d, has := x.Files[p]
		return x.Own[p] || has && d != s.st.Base.Files[p] && pristine(p) ||
			!has && x.Own != nil && strings.HasPrefix(p, "/etc/systemd/system/yesnas-unlock-") // used to unlock the encrypted storage pool; gone once locked
	}
	for p := range x.Own {
		if d, ok := x.Files[p]; ok {
			s.st.Base.Files[p] = d
		} else {
			delete(s.st.Base.Files, p)
		}
	}
	n := len(s.st.Alerts)
	s.st.Alerts = slices.DeleteFunc(slices.Clone(s.st.Alerts), func(a Alert) bool {
		if a.Done > 0 {
			return false
		}
		switch a.Kind {
		case "file":
			return mine(a.Key)
		case "port":
			return slices.ContainsFunc(x.Ports, func(p Port) bool { return p.Ours && p.Port == a.port() })
		case "account":
			return slices.ContainsFunc(x.Accounts, func(c Account) bool { return c.Ours && !c.Admin && c.UID != 0 && c.Name == a.Key })
		}
		return false
	})
	return len(s.st.Alerts) != n
}

// again checks whether programs the user said were "not me" have started running again, and stops them if so.
func (s *Service) again(ctx context.Context) {
	s.mu.Lock()
	list := slices.Clone(s.st.Alerts)
	s.mu.Unlock()
	for _, a := range list {
		if a.Kind != "proc" || a.Done == 0 {
			continue
		}
		s.acting.Lock()
		pids, err := s.pause(ctx, a.Key, a.PIDs)
		if err == nil && len(pids) > len(a.PIDs) {
			s.put(ctx, a.ID, func(x *Alert) { x.PIDs = pids })
			s.rec.Record(events.Warn, source, "It started again and was paused: "+a.name())
		}
		s.acting.Unlock()
	}
}

var seq int64

// newID is the alert ID, unique even within the same millisecond; s.mu must be held.
func newID() string {
	seq++
	return strconv.FormatInt(time.Now().UnixMilli(), 36) + strconv.FormatInt(seq%1296, 36)
}

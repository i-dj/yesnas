package security

import (
	"bufio"
	"context"
	"fmt"
	"log/slog"
	"maps"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"yesnas/internal/events"
	"yesnas/internal/shares"
)

const (
	window     = time.Minute      // window in which to look for rename patterns
	keepOps    = 10 * time.Minute // how far back to look for changes when something happens
	follow     = 10 * time.Minute // how long to keep recording this device's changes after something happens
	sameExt    = 20               // number of files renamed to the same extension within a minute
	knownExt   = 5                // number of files renamed to a common ransomware extension
	appended   = 10               // number of files that had an extension appended to the original name
	maxChanges = 50000
	maxOps     = 20000
)

// Common ransomware extensions
var ransomExt = []string{".locked", ".lock", ".encrypted", ".enc", ".crypt", ".crypted", ".cry", ".crypto", ".cerber", ".locky", ".wncry", ".wcry", ".zepto", ".odin", ".ryk", ".lockbit", ".conti", ".phobos", ".djvu", ".stop", ".akira", ".play", ".royal", ".blackcat", ".hive", ".makop", ".dharma", ".eking", ".deadbolt", ".qlocker", ".7z.encrypted", ".pay", ".ransom"}

// Change is the change to one file: on rename To is the new name, on delete it is empty. Both are full paths.
type Change struct {
	At   int64  `json:"at"`
	From string `json:"from"`
	To   string `json:"to,omitempty"`
}

// Incident is a suspected ransomware event.
type Incident struct {
	ID       string   `json:"id"`
	At       int64    `json:"at"`    // time of the first change; restore uses snapshots from before it
	Found    int64    `json:"found"` // time it was found
	IP       string   `json:"ip"`
	User     string   `json:"user"`
	Share    string   `json:"share"`
	Why      string   `json:"why"`
	Count    int      `json:"count"`
	Banned   bool     `json:"banned"`
	Snapped  int      `json:"snapped"`            // number of snapshots taken
	Restored string   `json:"restored,omitempty"` // which snapshot was used to restore
	Done     bool     `json:"done"`
	Changes  []Change `json:"changes,omitempty"`
}

type op struct {
	at                    time.Time
	user, share, from, to string
}

type stamp struct {
	size int64
	mod  time.Time
}

type watcher struct {
	cancel context.CancelFunc
	mu     sync.Mutex
	ops    map[string][]op      // device → recent changes
	open   map[string]time.Time // device → until when to keep recording after the incident
	ids    map[string]string    // device → the incident being recorded
	base   map[string]stamp     // original state of the decoy files
	quiet  time.Time            // decoys also change when files are restored; no reports before this time
	err    string
}

func (w *watcher) problem() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.err
}

func (s *Service) startWatch(ctx context.Context) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.watch != nil {
		return
	}
	ctx, cancel := context.WithCancel(ctx)
	w := &watcher{cancel: cancel, ops: map[string][]op{}, open: map[string]time.Time{}, ids: map[string]string{}, base: map[string]stamp{}}
	s.watch = w
	go s.follow(ctx, w)
	go s.decoys(ctx, w)
}

func (s *Service) stopWatch() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.watch != nil {
		s.watch.cancel()
		s.watch = nil
	}
}

// follow reads the Samba audit log: who renamed or deleted which file from which device.
func (s *Service) follow(ctx context.Context, w *watcher) {
	for ctx.Err() == nil {
		cmd := exec.CommandContext(ctx, "journalctl", "--follow", "--lines=0", "--output=cat", "--identifier=smbd_audit")
		out, err := cmd.StdoutPipe()
		if err == nil {
			err = cmd.Start()
		}
		if err == nil {
			w.mu.Lock()
			w.err = ""
			w.mu.Unlock()
			sc := bufio.NewScanner(out)
			sc.Buffer(make([]byte, 64<<10), 1<<20)
			for sc.Scan() {
				if x, ip, ok := s.parse(sc.Text()); ok {
					s.seen(ctx, w, ip, x)
				}
			}
			err = cmd.Wait()
		}
		if ctx.Err() != nil {
			return
		}
		slog.Warn("follow samba audit", "err", err)
		w.mu.Lock()
		w.err = "Can't read the file change log, so ransomware protection can only rely on decoy files"
		w.mu.Unlock()
		select {
		case <-ctx.Done():
		case <-time.After(time.Minute):
		}
	}
}

// parse reads one audit record: user|IP|share|operation|result|path[|new path]; the path is relative to the share.
func (s *Service) parse(line string) (op, string, bool) {
	f := strings.Split(line, "|")
	if len(f) < 6 || f[4] != "ok" || f[3] != "renameat" && f[3] != "unlinkat" || f[3] == "renameat" && len(f) < 7 {
		return op{}, "", false
	}
	base := ""
	for _, p := range s.Shared() {
		if p.Name == f[2] {
			base = p.Path
		}
	}
	if base == "" {
		return op{}, "", false
	}
	// Samba records full paths; just in case, relative paths are taken as relative to the share. Paths outside shares are dropped
	abs := func(p string) string {
		if filepath.IsAbs(p) {
			return filepath.Clean(p)
		}
		return filepath.Join(base, filepath.Clean("/"+p))
	}
	in := func(p string) bool { return p == base || strings.HasPrefix(p, base+"/") }
	x := op{at: time.Now(), user: f[0], share: f[2], from: abs(f[5])}
	if f[3] == "renameat" {
		x.to = abs(f[6])
	}
	if !in(x.from) || x.to != "" && !in(x.to) {
		return op{}, "", false
	}
	return x, f[1], true
}

func ext(p string) string { return strings.ToLower(filepath.Ext(p)) }

// seen records a change and checks whether ransomware is making it.
func (s *Service) seen(ctx context.Context, w *watcher, ip string, x op) {
	w.mu.Lock()
	if until, ok := w.open[ip]; ok && x.at.Before(until) {
		id := w.ids[ip]
		w.mu.Unlock()
		s.mu.Lock()
		for i := range s.st.Incidents {
			if inc := &s.st.Incidents[i]; inc.ID == id && len(inc.Changes) < maxChanges {
				inc.Changes = append(inc.Changes, Change{x.at.UnixMilli(), x.from, x.to})
				inc.Count++
			}
		}
		s.mu.Unlock()
		return
	}
	list := append(w.ops[ip], x)
	for len(list) > 0 && (time.Since(list[0].at) > keepOps || len(list) > maxOps) {
		list = list[1:]
	}
	w.ops[ip] = list
	why := judge(list, x)
	w.mu.Unlock()
	if why != "" {
		s.alarm(ctx, w, ip, x.user, x.share, why)
	}
}

// judge checks whether the last minute of changes looks like ransomware and, if so, explains why.
func judge(list []op, last op) string {
	if slices.Contains(shares.Decoys, filepath.Base(last.from)) {
		if last.to == "" {
			return "deleted a decoy file"
		}
		return "renamed a decoy file"
	}
	exts, known, added, n := map[string]int{}, 0, 0, 0
	for _, x := range slices.Backward(list) {
		if time.Since(x.at) > window {
			break
		}
		if x.to == "" || ext(x.to) == ext(x.from) || ext(x.to) == "" {
			continue
		}
		n++
		exts[ext(x.to)]++
		if slices.Contains(ransomExt, ext(x.to)) {
			known++
		}
		if strings.HasPrefix(x.to, x.from+".") {
			added++
		}
	}
	top, most := "", 0
	for e, c := range exts {
		if c > most {
			top, most = e, c
		}
	}
	switch {
	case known >= knownExt, most >= sameExt && most*10 >= n*7, added >= appended:
		return fmt.Sprintf("renamed %d files to %s within 1 minute", most, top)
	}
	return ""
}

// decoys checks the decoy files every 10 seconds; changes not made through a share (such as containers or NFS) are caught too.
func (s *Service) decoys(ctx context.Context, w *watcher) {
	tick := time.NewTicker(10 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		for _, p := range s.Shared() {
			if shares.Machine(p.Name) {
				continue
			}
			for _, n := range shares.Decoys {
				path := filepath.Join(p.Path, n)
				i, err := os.Lstat(path)
				w.mu.Lock()
				old, known := w.base[path]
				now := stamp{}
				if err == nil {
					now = stamp{i.Size(), i.ModTime()}
					w.base[path] = now
				} else {
					delete(w.base, path)
				}
				ip, user := w.last(p.Name)
				w.mu.Unlock()
				if known && now != old && time.Now().After(w.quiet) {
					why := "changed a decoy file"
					if err != nil {
						why = "removed a decoy file"
					}
					s.alarm(ctx, w, ip, user, p.Name, why)
				}
			}
		}
	}
}

// last is the device that last changed this share within two minutes; w.mu must be taken first.
func (w *watcher) last(share string) (ip, user string) {
	var at time.Time
	for k, list := range w.ops {
		if len(list) > 0 && list[len(list)-1].share == share && list[len(list)-1].at.After(at) && time.Since(list[len(list)-1].at) < 2*time.Minute {
			ip, user, at = k, list[len(list)-1].user, list[len(list)-1].at
		}
	}
	return ip, user
}

// alarm handles detected ransomware: block this device immediately, snapshot the storage pool holding the share, then notify the owner.
func (s *Service) alarm(ctx context.Context, w *watcher, ip, user, share, why string) {
	now := time.Now()
	w.mu.Lock()
	if until, ok := w.open[ip]; ok && now.Before(until) {
		w.mu.Unlock()
		return
	}
	inc := Incident{ID: strconv.FormatInt(now.UnixMilli(), 36), At: now.UnixMilli(), Found: now.UnixMilli(), IP: ip, User: user, Share: share, Why: why}
	for _, x := range w.ops[ip] {
		inc.Changes = append(inc.Changes, Change{x.at.UnixMilli(), x.from, x.to})
		inc.At = min(inc.At, x.at.UnixMilli())
	}
	inc.Count = len(inc.Changes)
	w.open[ip], w.ids[ip] = now.Add(follow), inc.ID
	delete(w.ops, ip)
	w.mu.Unlock()

	who := ip
	if who == "" {
		who = "An unknown device"
	}
	slog.Warn("ransomware", "ip", ip, "user", user, "share", share, "why", why)
	// block first, then snapshot: a snapshot takes seconds, and it must not keep changing files meanwhile
	if a := net.ParseIP(ip); a != nil && !a.IsLoopback() {
		if err := s.ban(ctx, ip, "Suspected ransomware", 0); err != nil {
			slog.Warn("ban", "ip", ip, "err", err)
		} else {
			inc.Banned = true
		}
	}
	roots := map[string]string{}
	for _, p := range s.Shared() {
		if r := s.Root(p.Path); r != "" {
			roots[r] = p.Path
		}
	}
	for _, path := range slices.Sorted(maps.Values(roots)) {
		if err := s.Take(ctx, path, "Ransomware protection "+now.Format("01-02 15:04")); err != nil {
			slog.Warn("ransom snapshot", "path", path, "err", err)
		} else {
			inc.Snapped++
		}
	}
	s.mu.Lock()
	s.st.Incidents = append(s.st.Incidents[max(0, len(s.st.Incidents)-maxHistory+1):], inc)
	s.mu.Unlock()
	s.save(ctx)
	done := []string{}
	if inc.Banned {
		done = append(done, "Blocked the device")
	}
	if inc.Snapped > 0 {
		done = append(done, "Took snapshots")
	}
	msg := fmt.Sprintf("Suspected ransomware: %[1]s (%[2]s) %[4]s in \"%[3]s\"", who, user, share, why)
	if user == "" {
		msg = fmt.Sprintf("Suspected ransomware: %[1]s %[3]s in \"%[2]s\"", who, share, why)
	}
	if len(done) > 0 {
		msg += ", " + strings.Join(done, ", ")
	}
	s.rec.Record(events.Error, source, msg+". Restore files in Settings → System → Protection")
}

func (s *Service) dismiss(ctx context.Context, id string) {
	s.mu.Lock()
	share := ""
	for i := range s.st.Incidents {
		if s.st.Incidents[i].ID == id {
			s.st.Incidents[i].Done = true
			share = s.st.Incidents[i].Share
		}
	}
	s.mu.Unlock()
	s.save(ctx)
	if share != "" {
		s.rec.Record(events.Info, source, "Dismissed the ransomware alert on "+share)
	}
}

// restore brings the damaged files back from the snapshot before the incident and deletes the encrypted copies.
func (s *Service) restore(ctx context.Context, id string) error {
	s.mu.Lock()
	var inc *Incident
	for i := range s.st.Incidents {
		if s.st.Incidents[i].ID == id {
			inc = &s.st.Incidents[i]
		}
	}
	if inc == nil {
		s.mu.Unlock()
		return fmt.Errorf("This incident no longer exists")
	}
	at, changes := inc.At, slices.Clone(inc.Changes)
	s.mu.Unlock()

	type pair struct{ files, drop []string }
	byRoot := map[string]*pair{}
	seen := map[string]bool{}
	for _, c := range changes {
		root := s.Root(c.From)
		if root == "" || seen[c.From] {
			continue
		}
		seen[c.From] = true
		rel := func(p string) string { return strings.TrimPrefix(p, root+"/") }
		p := byRoot[root]
		if p == nil {
			p = &pair{}
			byRoot[root] = p
		}
		drop := ""
		if c.To != "" && s.Root(c.To) == root {
			drop = rel(c.To)
		}
		p.files, p.drop = append(p.files, rel(c.From)), append(p.drop, drop)
	}
	if len(byRoot) == 0 {
		return fmt.Errorf("No files can be restored from snapshots")
	}
	var used []string
	for root, p := range byRoot {
		name, err := s.Recover(ctx, root, at, p.files, p.drop)
		if err != nil {
			return err
		}
		used = append(used, name)
	}
	s.mu.Lock()
	for i := range s.st.Incidents {
		if s.st.Incidents[i].ID == id {
			s.st.Incidents[i].Restored = strings.Join(used, ", ")
			s.st.Incidents[i].Done = true
		}
	}
	s.mu.Unlock()
	s.save(ctx)
	s.rec.Record(events.Info, source, fmt.Sprintf("Started restoring %[2]d files from snapshot \"%[1]s\"", strings.Join(used, ", "), len(seen)))
	s.mu.Lock()
	if s.watch != nil {
		s.watch.mu.Lock()
		s.watch.quiet = time.Now().Add(30 * time.Minute)
		s.watch.mu.Unlock()
	}
	s.mu.Unlock()
	// put back decoys that were deleted
	if s.Audit != nil {
		go func() { _ = s.Audit(context.WithoutCancel(ctx), true) }()
	}
	return nil
}

// Package backup backs up folders on a schedule to a local storage pool or network storage.
//
// Each version is a complete folder; unchanged files are hard-linked to the previous version, take no space, and can be opened directly.
// Location: backup folder/job name-ID/20261207-030000/folder name.
package backup

import (
	"cmp"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"yesnas/internal/i18n"

	"yesnas/internal/events"
	"yesnas/internal/settings"
	"yesnas/internal/sharing"
	"yesnas/internal/steady"
	"yesnas/internal/sys"
)

const (
	key    = "backups"
	topic  = "backups"
	source = "Backup"
	// Sys is the special items among backup contents: the YesNAS database and Compose files.
	Sys    = "system-config"
	manual = "Manual"
	marker = ".yesnas-backup" // marker in each version, whose content is the job ID; only your own are cleaned up
	stamp  = "20060102-150405"
)

type Dest struct {
	Vol   string  `json:"vol"` // storage pool
	Dir   string  `json:"dir"`
	Name  string  `json:"name"`
	State string  `json:"state"` // new ok fail running
	Good  int64   `json:"good"`
	Vers  []int64 `json:"vers"` // newest first, in milliseconds
	Note  string  `json:"note"`
	Pct   float64 `json:"pct"`
	Size  uint64  `json:"size"` // size of everything in the latest version
	// Folder is the folder in Dir that holds this job; empty means directly in Dir
	Folder string `json:"folder"`
}

// Run is the record of one backup, one per location.
type Run struct {
	Time  int64  `json:"time"` // start time, in milliseconds
	Took  int64  `json:"took"`
	Name  string `json:"name"`  // where it was backed up to
	State string `json:"state"` // ok fail stop
	Note  string `json:"note"`
}

const keepRuns = 30

type result struct {
	vers []int64
	note string
	size uint64
	sent uint64 // transferred this time
}

func summary(kind string, sent uint64) string {
	if kind != "Full" && sent == 0 {
		return "No new content"
	}
	return kind + " " + human(sent)
}

type Job struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Srcs     []string `json:"srcs"`
	Mode     string   `json:"mode"` // inc full mirror
	Schedule string   `json:"schedule"`
	Versions int      `json:"versions"`
	Paused   bool     `json:"paused"`
	// Next is the next run time, computed in the server's time zone when published; 0 for manual and paused jobs
	Next  int64  `json:"next"`
	Dests []Dest `json:"dests"`
	// Created is the creation time in milliseconds; 0 means unknown
	Created int64 `json:"created"`
	// Checked is the last time the schedule was looked at, used to catch up on missed runs after a restart
	Checked int64 `json:"checked"`
	// Restoring is the progress of a restore in progress; -1 means none
	Restoring float64 `json:"restoring"`
	// Rate is the speed of the backup or restore running now, in bytes per second
	Rate float64 `json:"rate,omitempty"`
	// Folder is the folder where early jobs put backups; it is empty for new jobs, see Dest.Folder
	Folder string `json:"folder"`
	// From is which folder holds each item, named after the storage it originally came from. Earlier content is kept too and must be found when cleaning old versions
	From map[string]string `json:"from"`
	// Flat is set for a job made with one item: its contents go straight into the version folder, with no folder of their own,
	// so restoring elsewhere puts them right in the chosen folder. Jobs made earlier keep their layout so incremental backups go on.
	Flat bool `json:"flat,omitempty"`
	// Items is the folder each item has in a version when there are several: the storage's name for a whole storage, otherwise the folder's own name.
	// Nil for jobs made before it was kept, which use each folder's own name.
	Items map[string]string `json:"items,omitempty"`
	// Runs are the recent execution records, newest first
	Runs []Run `json:"runs"`
}

type Volumes interface{ Volumes() []sharing.Volume }

type Recorder interface {
	Record(level events.Level, source, msg string)
	// RecordNote records with details under the message, one per line
	RecordNote(level events.Level, source, msg, note string)
}

type Jobs interface {
	BeginProgress(source, name, detail string) (step func(pct float64), end func(error))
}

type Publisher interface{ Publish(topic string, v any) }

type Service struct {
	store *settings.Store
	vols  Volumes
	rec   Recorder
	tasks Jobs
	pub   Publisher
	// Config writes the system config to dir.
	Config func(ctx context.Context, dir string) error
	// Net is the network storage that can hold backups; backup content can only come from this machine.
	Net func() []sharing.Volume
	// Configure writes the rclone config for a network storage into dir, used for direct uploads such as to cloud drives.
	Configure func(ctx context.Context, id, dir string) (conf, root string, err error)
	// Where is which server, or which folder of which account, a network storage actually is; self means it is this NAS.
	Where func(id string) (server, dir string, self bool)
	// Renew is called after the config in dir has been used, to save the logins rclone renewed.
	Renew func(id, dir string)

	ctx context.Context // Run's ctx; stops running operations on exit
	wg  sync.WaitGroup

	mu   sync.Mutex
	list []*Job
	busy map[string]context.CancelFunc // jobs currently backing up or restoring
}

func New(ctx context.Context, p *settings.Store, v Volumes, r Recorder, t Jobs, pub Publisher) (*Service, error) {
	s := &Service{store: p, vols: v, rec: r, tasks: t, pub: pub, ctx: ctx, busy: map[string]context.CancelFunc{}}
	if err := p.Load(ctx, key, &s.list); err != nil {
		return nil, err
	}
	for _, j := range s.list {
		j.Restoring, j.Rate = -1, 0
		// older versions stored these in Chinese
		j.Schedule = i18n.LegacySchedule(j.Schedule)
		for i, p := range j.Srcs {
			j.Srcs[i] = i18n.LegacySource(p, Sys)
		}
		for i := range j.Runs {
			j.Runs[i].Note = i18n.LegacyBackupNote(j.Runs[i].Note)
		}
		for i := range j.Dests {
			j.Dests[i].Note = i18n.LegacyBackupNote(j.Dests[i].Note)
		}
		for i := range j.Dests {
			if d := &j.Dests[i]; d.State == "running" {
				d.State, d.Note = "fail", "Interrupted by a restart"
			}
		}
	}
	s.publish()
	return s, nil
}

// places are the places that can hold backups.
// Dated fills in creation times for jobs created earlier, found from the log.
func (s *Service) Dated(ctx context.Context, first func(ctx context.Context, msg, end string) (int64, error)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	found := false
	for _, j := range s.list {
		if j.Created == 0 {
			j.Created, _ = first(ctx, "Created task "+j.Name, fmt.Sprintf("Deleted task %s. The backed-up data was kept.", j.Name)) // look up by the exact log text
			found = found || j.Created > 0
		}
	}
	if found {
		s.save()
	}
}

func (s *Service) places() []sharing.Volume {
	out := slices.Clone(s.vols.Volumes())
	if s.Net != nil {
		out = append(out, s.Net()...)
	}
	return out
}

func (s *Service) Run(ctx context.Context) error {
	tick := time.NewTicker(30 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			s.mu.Lock()
			for _, stop := range s.busy {
				stop()
			}
			s.mu.Unlock()
			s.wg.Wait()
			return nil
		case <-tick.C:
			now := sys.Now()
			s.mu.Lock()
			due := []string{}
			for _, j := range s.list {
				if _, busy := s.busy[j.ID]; !busy && !j.Paused && previous(j.Schedule, now).UnixMilli() > j.Checked {
					j.Checked = now.UnixMilli()
					due = append(due, j.ID)
				}
			}
			s.mu.Unlock()
			for _, id := range due {
				if err := s.start(id, ""); err != nil {
					slog.Warn("backup", "err", err)
				}
			}
		}
	}
}

var plan = regexp.MustCompile(`^(Daily|Sundays|Mondays|Tuesdays|Wednesdays|Thursdays|Fridays|Saturdays) at ([01]\d|2[0-3]):([0-5]\d)$`)

var week = []string{"Sundays", "Mondays", "Tuesdays", "Wednesdays", "Thursdays", "Fridays", "Saturdays"}

func validPlan(p string) bool { return p == manual || p == "Hourly" || plan.MatchString(p) }

// previous is the time the schedule last should have run; zero for manual jobs.
func previous(p string, now time.Time) time.Time {
	if p == "Hourly" {
		return now.Truncate(time.Hour)
	}
	m := plan.FindStringSubmatch(p)
	if m == nil {
		return time.Time{}
	}
	var h, min int
	_, _ = fmt.Sscan(m[2], &h)
	_, _ = fmt.Sscan(m[3], &min)
	at := func(back int) time.Time {
		return time.Date(now.Year(), now.Month(), now.Day()-back, h, min, 0, 0, now.Location())
	}
	for back := 0; ; back++ {
		t := at(back)
		if !t.After(now) && (m[1] == "Daily" || m[1] == week[t.Weekday()]) {
			return t
		}
	}
}

// next is the time the schedule next runs; zero for manual jobs.
func next(p string, now time.Time) time.Time {
	switch {
	case p == "Hourly":
		return previous(p, now.Add(time.Hour))
	case plan.MatchString(p) && !strings.HasPrefix(p, "Daily"):
		return previous(p, now.AddDate(0, 0, 7))
	}
	return previous(p, now.AddDate(0, 0, 1))
}

/* —— everything below needs mu first —— */

func (s *Service) find(id string) *Job {
	if i := slices.IndexFunc(s.list, func(j *Job) bool { return j.ID == id }); i >= 0 {
		return s.list[i]
	}
	return nil
}

func (s *Service) save() {
	if err := s.store.Save(context.Background(), key, s.list); err != nil {
		slog.Error("save backups", "err", err)
	}
	s.publish()
}

// publish emits a copy, so later changes don't affect it.
func (s *Service) publish() {
	out := make([]Job, len(s.list))
	for i, j := range s.list {
		out[i] = *j
		out[i].Dests = slices.Clone(j.Dests)
		out[i].Next = 0
		if t := next(j.Schedule, sys.Now()); !j.Paused && !t.IsZero() {
			out[i].Next = t.UnixMilli()
		}
	}
	s.pub.Publish(topic, out)
}

/* —— changes —— */

func (s *Service) put(in Job) error {
	in.Name = strings.TrimSpace(in.Name)
	switch {
	case in.Name == "" || len([]rune(in.Name)) > 40:
		return errors.New("Name must be 1–40 characters")
	case len(in.Srcs) == 0 || len(in.Dests) == 0:
		return errors.New("Choose what to back up and where")
	case !slices.Contains([]string{"inc", "full", "mirror"}, in.Mode) || !validPlan(in.Schedule) || in.Versions < 1 || in.Versions > 365:
		return errors.New("Invalid settings")
	}
	places := s.places()
	for i, p := range in.Srcs {
		if p == Sys {
			continue
		}
		in.Srcs[i] = filepath.Clean(p)
		v := volumeOf(in.Srcs[i], places)
		if v == nil {
			return errors.New("Couldn't read " + p)
		}
		if v.Kind != "" {
			if err := s.reach(v, in.Srcs[i], in.Dests); err != nil {
				return err
			}
		}
	}
	found := make([][]string, len(in.Dests)) // what already exists in the cloud drive folder
	for i, d := range in.Dests {             // try now, rather than waiting to fail in the middle of the night
		if v := byID(d.Vol, places); v != nil && v.Kind != "" {
			root := filepath.Join(v.Path, filepath.Clean("/"+d.Dir))
			if slices.ContainsFunc(in.Srcs, func(p string) bool { return inside(root, p) }) {
				return errors.New("A backup can't be stored inside the folders it backs up")
			}
			var err error
			if v.ReadOnly {
				err = errors.New("is read-only")
			} else if cloudy(v.Kind) {
				found[i], err = s.tryCloud(v, strings.Trim(filepath.Clean("/"+d.Dir), "/"))
			} else if t, e := try(root); e != nil {
				err = e
			} else {
				err = t.fit(in.Mode)
			}
			if err != nil {
				what := "Couldn't create task %s: %s %s"
				if in.ID != "" {
					what = "Couldn't edit task %s: %s %s"
				}
				s.rec.Record(events.Error, source, fmt.Sprintf(what, in.Name, v.Name, err))
				return fmt.Errorf("%s %w", v.Name, err)
			}
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	old := s.find(in.ID)
	if in.ID != "" && old == nil {
		return errors.New("Task not found. Refresh the page.")
	}
	if _, busy := s.busy[in.ID]; busy {
		return errors.New("The task is running. Wait for it to finish.")
	}
	for i := range in.Dests {
		d := &in.Dests[i]
		d.Dir = strings.Trim(filepath.Clean("/"+d.Dir), "/")
		v := byID(d.Vol, places)
		if old != nil {
			if k := slices.IndexFunc(old.Dests, func(o Dest) bool { return o.Vol == d.Vol && o.Dir == d.Dir }); k >= 0 {
				*d = old.Dests[k]
				continue
			}
		}
		if v == nil {
			return errors.New("The storage isn't connected")
		}
		root := filepath.Join(v.Path, d.Dir)
		for _, p := range in.Srcs {
			if inside(root, p) {
				return errors.New("A backup can't be stored inside the folders it backs up")
			}
		}
		*d = Dest{Vol: d.Vol, Dir: d.Dir, Name: v.Name, State: "new", Vers: []int64{}}
		if cloudy(v.Kind) && (old == nil || old.Folder == "") {
			d.Folder = s.spot(in, *d, found[i])
		}
	}
	// even if the existing location is unchanged, check again: the backup source may have changed to its parent
	for _, d := range in.Dests {
		if v := byID(d.Vol, places); v != nil && slices.ContainsFunc(in.Srcs, func(p string) bool { return inside(filepath.Join(v.Path, d.Dir), p) }) {
			return errors.New("A backup can't be stored inside the folders it backs up")
		}
	}
	in.Restoring, in.Checked = -1, time.Now().UnixMilli()
	if old != nil {
		in.Paused, in.Folder, in.Runs, in.From = old.Paused, old.Folder, old.Runs, from(in.Srcs, old.From, places)
		in.Created = old.Created
		in.Flat, in.Items = old.Flat && len(in.Srcs) == 1, nil
		if !in.Flat && (old.Flat || old.Items != nil) {
			in.Items = items(in.Srcs, old.Items, places)
		}
		*old = in
		s.rec.Record(events.Info, source, "Edited task "+in.Name)
	} else {
		in.ID, in.Folder, in.Paused, in.Runs = strings.ToLower(rand.Text()[:8]), "", false, nil
		in.From, in.Created = from(in.Srcs, nil, places), in.Checked
		in.Flat, in.Items = len(in.Srcs) == 1, nil
		if !in.Flat {
			in.Items = items(in.Srcs, nil, places)
		}
		s.list = append(s.list, &in)
		s.rec.Record(events.Info, source, "Created task "+in.Name)
	}
	s.save()
	return nil
}

func (s *Service) pause(id string, on bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	j := s.find(id)
	if j == nil {
		return errors.New("Task not found. Refresh the page.")
	}
	j.Paused, j.Checked = on, time.Now().UnixMilli()
	s.rec.Record(events.Info, source, map[bool]string{true: "Paused task ", false: "Resumed task "}[on]+j.Name)
	s.save()
	return nil
}

// remove deletes only the job; the backed-up data stays.
func (s *Service) remove(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if stop := s.busy[id]; stop != nil {
		return errors.New("The task is running. Stop it first.")
	}
	if j := s.find(id); j != nil {
		s.rec.Record(events.Info, source, fmt.Sprintf("Deleted task %s. The backed-up data was kept.", j.Name))
	}
	s.list = slices.DeleteFunc(s.list, func(j *Job) bool { return j.ID == id })
	s.save()
	return nil
}

func (s *Service) stop(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if stop := s.busy[id]; stop != nil {
		stop()
		if j := s.find(id); j != nil {
			s.rec.Record(events.Info, source, "Stopped backing up "+j.Name)
		}
	}
}

/* —— which folder it goes in —— */

// home is the folder in d that holds j's backups.
func (d Dest) home(j Job) string { return path.Join(d.Dir, j.Folder, d.Folder) }

// spot chooses the folder in the cloud drive for backups; names are what already exists in the chosen folder. Normally it is used directly;
// if other backups are already there, a new one named after the job is created, because each backup on a cloud drive has its own latest. Hold mu when calling.
func (s *Service) spot(in Job, d Dest, names []string) string {
	own := []string{latest, oldDir, fullDir, versDir, stateFile}
	taken := func(name string) bool {
		at := path.Join(d.Dir, name)
		return slices.ContainsFunc(s.list, func(j *Job) bool {
			return j.ID != in.ID && slices.ContainsFunc(j.Dests, func(o Dest) bool { return o.Vol == d.Vol && strings.EqualFold(o.home(*j), at) })
		})
	}
	if !taken("") && !slices.ContainsFunc(names, func(n string) bool { return slices.Contains(own, strings.ToLower(n)) }) {
		return ""
	}
	base := strings.NewReplacer("/", "_", "\x00", "").Replace(strings.TrimLeft(in.Name, ". "))
	if base == "" || slices.Contains(own, strings.ToLower(base)) {
		base = strings.TrimSpace("Back up " + base)
	}
	name := base
	for i := 2; taken(name) || slices.ContainsFunc(names, func(n string) bool { return strings.EqualFold(nfc(n), nfc(name)) }); i++ {
		name = fmt.Sprintf("%s %d", base, i)
	}
	return name
}

/* —— backup and restore —— */

// begin claims a job and returns its copy.
func (s *Service) begin(id string) (Job, context.Context, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	j := s.find(id)
	if j == nil {
		return Job{}, nil, errors.New("Task not found. Refresh the page.")
	}
	if _, busy := s.busy[id]; busy {
		return Job{}, nil, errors.New("The task is running")
	}
	ctx, cancel := context.WithCancel(s.ctx)
	s.busy[id] = cancel
	s.wg.Add(1)
	c := *j
	c.Dests = slices.Clone(j.Dests)
	return c, ctx, nil
}

func (s *Service) end(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.busy[id]()
	delete(s.busy, id)
	if j := s.find(id); j != nil {
		j.Rate = 0
	}
	s.save()
	s.wg.Done()
}

func (s *Service) patch(id, vol, dir string, f func(*Dest)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if j := s.find(id); j != nil {
		for i := range j.Dests {
			if d := &j.Dests[i]; d.Vol == vol && d.Dir == dir {
				f(d)
			}
		}
	}
	s.publish()
}

// start backs up to all locations; when only is not empty, back up only that one.
func (s *Service) start(id, only string) error {
	j, ctx, err := s.begin(id)
	if err != nil {
		return err
	}
	for _, d := range j.Dests {
		if only == "" || d.Vol == only {
			s.patch(id, d.Vol, d.Dir, func(d *Dest) { d.State, d.Pct = "running", 0 })
		}
	}
	s.rec.RecordNote(events.Info, source, "Started backing up "+j.Name, j.opening(only))
	go func() {
		defer s.end(id)
		for _, d := range j.Dests {
			if only != "" && d.Vol != only {
				continue
			}
			s.toDest(ctx, j, d)
		}
	}()
	return nil
}

func (s *Service) toDest(ctx context.Context, j Job, d Dest) {
	step, end := s.tasks.BeginProgress(source, "Back up "+j.Name, "To "+d.Name)
	run := Run{Time: time.Now().UnixMilli(), Name: d.Name, State: "ok"}
	var m meter
	res, err := s.copyTo(ctx, j, d, func(pct float64, sent int64) {
		step(pct)
		s.speed(j.ID, m.add(sent))
		s.patch(j.ID, d.Vol, d.Dir, func(d *Dest) { d.Pct = pct })
	})
	if ctx.Err() != nil {
		err, run.State = errors.New("Stopped"), "stop"
	} else if err != nil {
		run.State = "fail"
	}
	run.Took, run.Note = time.Now().UnixMilli()-run.Time, res.note
	if err != nil {
		run.Note = err.Error()
	}
	end(err)
	s.record(j.ID, run)
	s.patch(j.ID, d.Vol, d.Dir, func(d *Dest) {
		d.Pct = 0
		if err != nil {
			d.State, d.Note = "fail", err.Error()
			return
		}
		d.State, d.Note, d.Vers, d.Good, d.Size = "ok", res.note, res.vers, res.vers[0], res.size
	})
	if errors.Is(err, context.Canceled) {
		return // stopped by hand; that was logged when it was stopped
	}
	if err != nil {
		s.rec.RecordNote(events.Error, source, fmt.Sprintf("%s → %s failed: %s", j.Name, d.Name, err), run.summary(res))
		return
	}
	s.rec.RecordNote(events.OK, source, fmt.Sprintf("%s → %s complete · %s", j.Name, d.Name, res.note), run.summary(res))
}

// opening is the details of a backup that is starting: when, where to, what kind, and when the last one was.
func (j Job) opening(only string) string {
	var to []string
	last := int64(0)
	for _, d := range j.Dests {
		if only == "" || d.Vol == only {
			to, last = append(to, d.Name), max(last, d.Good)
		}
	}
	lines := []string{
		fmt.Sprintf("Started at %s", clock(time.Now().UnixMilli(), 0)),
		fmt.Sprintf("Backing up to %s", strings.Join(to, ", ")),
		map[string]string{"inc": "Incremental backup", "full": "Full backup", "mirror": "Mirror backup"}[j.Mode],
	}
	if last > 0 {
		lines = append(lines, fmt.Sprintf("Last backup %s", clock(last, 0)))
	}
	return strings.Join(lines, "\n")
}

// summary is the details of a finished backup: when it ran, how long, how much was sent and how big the backup is.
func (r Run) summary(res result) string {
	end := r.Time + r.Took
	lines := []string{fmt.Sprintf("Started at %s, ended at %s", clock(r.Time, 0), clock(end, r.Time)), took(r.Took)}
	if res.sent > 0 {
		lines = append(lines, fmt.Sprintf("Sent %s, average %s/s", human(res.sent), human(uint64(float64(res.sent)*1000/float64(max(r.Took, 1))))))
	}
	switch n := len(res.vers); {
	case r.State != "ok":
	case n == 1:
		lines = append(lines, fmt.Sprintf("Backup size %s, 1 version kept", human(res.size)))
	default:
		lines = append(lines, fmt.Sprintf("Backup size %s, %d versions kept", human(res.size), n))
	}
	return strings.Join(lines, "\n")
}

// clock writes a time in the system time zone; the date is left out when it is the same day as since.
func clock(ms, since int64) string {
	loc := sys.Now().Location()
	t := time.UnixMilli(ms).In(loc)
	if since > 0 && time.UnixMilli(since).In(loc).YearDay() == t.YearDay() {
		return t.Format("15:04")
	}
	return t.Format("2006-01-02 15:04")
}

func took(ms int64) string {
	d := time.Duration(ms) * time.Millisecond
	switch {
	case d < time.Minute:
		return fmt.Sprintf("Took %d s", max(1, int(d.Seconds())))
	case d < time.Hour:
		return fmt.Sprintf("Took %d min %d s", int(d.Minutes()), int(d.Seconds())%60)
	}
	return fmt.Sprintf("Took %d h %d min", int(d.Hours()), int(d.Minutes())%60)
}

// record notes one execution; it always swaps in a new slice, so what was published is unaffected.
func (s *Service) record(id string, r Run) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if j := s.find(id); j != nil {
		j.Runs = append([]Run{r}, j.Runs[:min(len(j.Runs), keepRuns-1)]...)
	}
}

func (s *Service) copyTo(ctx context.Context, j Job, d Dest, step progress) (result, error) {
	places := s.places()
	v := byID(d.Vol, places)
	if v == nil {
		return result{}, errors.New("The storage isn't connected")
	}
	if v.ReadOnly {
		return result{}, errors.New("The storage is read-only")
	}
	// if the source can't be read, don't start: especially dangerous for a mirror, which would empty the backup too
	devs := make([]uint64, len(j.Srcs)) // after network storage disconnects only an empty folder is left, so a disconnect midway must be detectable too
	for i, p := range j.Srcs {
		if p == Sys {
			continue
		}
		from := volumeOf(p, places)
		if from != nil && from.Kind != "" && !mounted(from.Path) {
			return result{}, errors.New(from.Name + " isn't connected")
		}
		if st, err := os.Stat(p); from == nil || err != nil || !st.IsDir() {
			return result{}, errors.New("Couldn't read " + filepath.Base(p))
		}
		devs[i] = device(p)
	}
	if cloudy(v.Kind) {
		return s.toCloud(ctx, j, v, d, devs, step)
	}
	root := filepath.Join(v.Path, d.home(j))
	if err := os.MkdirAll(root, 0o700); err != nil {
		return result{}, errors.New("You don't have permission to write to " + root)
	}
	how := style{}
	if v.Kind != "" {
		t, err := try(root)
		if err == nil {
			err = t.fit(j.Mode)
		}
		if err != nil {
			return result{}, err
		}
		how = style{v.Kind, t.symlinks}
	}
	// several jobs may share one folder, told apart by the marker in the version. Early jobs have their own folder, all of which is theirs
	id := j.tag()
	if id == "" {
		if err := steady.WriteFile(filepath.Join(root, marker), []byte(j.ID), 0o600); err != nil {
			return result{}, errors.New("Couldn't write: " + err.Error())
		}
	}
	mirror, names, sum, unread := j.Mode == "mirror", j.names(), amount{}, 0
	base, last := int64(0), int64(0) // bytes sent by the items before, and by the current one
	old := j.versions(root)
	parts := j.parts(root)
	for _, p := range parts { // a backup interrupted under an older folder name goes on in the current one
		for _, old := range j.leftovers(p.root) {
			if old == p.work {
				continue
			}
			if _, e := os.Lstat(p.work); errors.Is(e, os.ErrNotExist) {
				_ = move(old, p.work, how)
			}
			_ = os.RemoveAll(old)
		}
	}
	// back puts back the previous version that was borrowed and modified during a mirror
	back := func() {
		for _, p := range parts {
			if p.last != "" {
				_ = move(p.work, p.last, how)
			}
		}
	}
	err := error(nil)
	for _, p := range parts {
		if last := ""; mirror && len(old) > 0 {
			if last = filepath.Join(p.root, folder(old[0])+suffix(id)); owned(last, id) {
				_ = os.RemoveAll(p.work)
				if err = move(last, p.work, how); err != nil {
					break
				}
				p.last = last
			}
		}
		if err = os.MkdirAll(p.work, 0o700); err != nil {
			break
		}
	}
	for i, p := range j.Srcs {
		if err != nil {
			break
		}
		to := filepath.Join(partOf(parts, i).work, names[i])
		if p == Sys {
			tmp, e := os.MkdirTemp("", "yesnas-config-")
			if err = cmp.Or(e, ctx.Err()); err != nil {
				break
			}
			err = s.Config(ctx, tmp)
			if err == nil {
				var n amount
				n, _, err = rsync(ctx, tmp, to, "", true, how, nil)
				sum.sent, sum.size = sum.sent+n.sent, sum.size+n.size
			}
			_ = os.RemoveAll(tmp)
			continue
		}
		link := ""
		if j.Mode == "inc" && len(old) > 0 {
			link = j.locate(root, old[0], names[i])
		}
		n, bad, e := rsync(ctx, p, to, link, true, how, func(pct float64, b int64) {
			last = b
			step((float64(i)*100+pct)/float64(len(j.Srcs)), base+b)
		})
		base, last = base+last, 0
		sum.sent, sum.size = sum.sent+n.sent, sum.size+n.size
		unread, err = unread+bad, e
		if err == nil && device(p) != devs[i] {
			err = errors.New(filepath.Base(p) + " disconnected partway through")
		}
	}
	for _, p := range parts {
		if err != nil {
			break
		}
		// remove folders that are no longer backed up; a flat version is all the one item's own content
		list, _ := os.ReadDir(p.work)
		for _, x := range list {
			if x.Name() != marker && !j.Flat && !slices.ContainsFunc(p.srcs, func(i int) bool { return names[i] == x.Name() }) {
				_ = os.RemoveAll(filepath.Join(p.work, x.Name()))
			}
		}
		if id != "" {
			err = steady.WriteFile(filepath.Join(p.work, marker), []byte(id), 0o600)
		}
	}
	if err != nil {
		back()
		return result{}, err
	}
	// must be later than existing versions: if the clock was set back, the new one would be cleaned up as old
	at := after(0)
	if len(old) > 0 {
		at = after(old[0])
	}
	name := folder(at) + suffix(id)
	for slices.ContainsFunc(parts, func(p *part) bool { _, err := os.Lstat(filepath.Join(p.root, name)); return err == nil }) {
		at += 1000
		name = folder(at) + suffix(id)
	}
	for i, p := range parts {
		if err := move(p.work, filepath.Join(p.root, name), how); err != nil {
			for _, p := range parts[:i] { // either all present or none
				_ = move(filepath.Join(p.root, name), p.work, how)
			}
			back()
			return result{}, err
		}
	}
	keep := j.Versions
	if mirror {
		keep = 1
	}
	all := j.versions(root)
	for _, t := range all[min(keep, len(all)):] {
		for _, r := range j.roots(root) {
			dir := filepath.Join(r, folder(t)+suffix(id))
			if !owned(dir, id) {
				continue
			}
			if err := drop(dir, id); err != nil && !errors.Is(err, os.ErrNotExist) {
				slog.Warn("backup prune", "err", err)
			}
			if r != root {
				_ = os.Remove(r) // only deletable once empty
			}
		}
	}
	kind := map[string]string{"inc": "Incremental", "full": "Full", "mirror": "Mirror"}[j.Mode] // the web page translates the parts of "Incremental 1.2 GB, 3 unreadable"
	if j.Mode == "inc" && len(old) == 0 {
		kind = "Full"
	}
	note := summary(kind, sum.sent)
	if unread > 0 {
		note += fmt.Sprintf(", %d unreadable", unread)
	}
	if how.kind != "" && !how.links {
		note += ", symbolic links not included"
	}
	return result{j.versions(root), note, sum.size, sum.sent}, nil
}

// restore restores the contents of a version to dir; when dir is empty, restore to the original location, overwriting files of the same name and not deleting extras.
func (s *Service) restore(id, vol string, ver int64, what []string, dir string) error {
	s.mu.Lock()
	j := s.find(id)
	var d *Dest
	if j != nil {
		for i := range j.Dests {
			if j.Dests[i].Vol == vol {
				c := j.Dests[i]
				d = &c
			}
		}
	}
	s.mu.Unlock()
	vols := s.vols.Volumes()
	v := byID(vol, s.places())
	if d == nil || v == nil || !slices.Contains(d.Vers, ver) {
		return errors.New("Version not found")
	}
	if dir != "" {
		if dir = filepath.Clean(dir); volumeOf(dir, vols) == nil {
			return errors.New("Choose a folder in a storage pool")
		}
	} else if slices.Contains(what, Sys) {
		return errors.New("System configuration can only be restored to a separate folder")
	}
	job, ctx, err := s.begin(id)
	if err != nil {
		return err
	}
	s.progress(id, 0)
	step, end := s.tasks.BeginProgress(source, "Restore "+job.Name, fmt.Sprintf("From %s to %s", d.Name, cmp.Or(dir, "the original location")))
	go func() {
		defer s.end(id)
		defer s.progress(id, -1)
		names := job.names()
		var err error
		var c *cloud
		var m meter
		if cloudy(v.Kind) {
			if c, err = s.dial(ctx, v, d.home(job)); err == nil {
				defer c.close()
			}
		}
		for i, p := range job.Srcs {
			if !slices.Contains(what, p) || err != nil {
				continue
			}
			to, how := p, style{v.Kind, true}
			if dir != "" {
				to = filepath.Join(dir, names[i])
			} else if o := volumeOf(p, s.places()); o == nil || o.Kind != "" && !mounted(o.Path) {
				err = errors.New("The storage at the original location isn't connected")
				break
			} else if o.ReadOnly {
				err = errors.New("The original location is read-only")
				break
			} else if cloudy(o.Kind) {
				how = style{"mount", false}
			} else if o.Kind != "" {
				how = style{o.Kind, false}
			}
			show := func(pct float64, sent int64) {
				step(pct)
				s.speed(id, m.add(sent))
				s.progress(id, pct)
			}
			if c != nil {
				if err = os.MkdirAll(to, 0o775); err != nil {
					err = errors.New("You don't have permission to write to " + to)
				} else {
					err = c.restore(ctx, ver, job.remote(i, names[i]), to, show)
				}
				continue
			}
			src := job.locate(filepath.Join(v.Path, d.home(job)), ver, names[i])
			if src == "" {
				err = errors.New("This version doesn't contain " + cmp.Or(names[i], filepath.Base(p)))
				break
			}
			if err = os.MkdirAll(to, 0o775); err != nil {
				err = errors.New("You don't have permission to write to " + to)
			} else {
				_, _, err = rsync(ctx, src, to, "", false, how, show)
			}
		}
		if ctx.Err() != nil {
			err = errors.New("Stopped")
		}
		end(err)
		if err != nil {
			s.rec.Record(events.Error, source, fmt.Sprintf("Couldn't restore %s: %s", job.Name, err))
			return
		}
		s.rec.Record(events.OK, source, fmt.Sprintf("Restored %s to %s", job.Name, cmp.Or(dir, "the original location")))
	}()
	return nil
}

func (s *Service) progress(id string, pct float64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if j := s.find(id); j != nil {
		j.Restoring = pct
		if pct < 0 {
			j.Rate = 0
		}
	}
	s.publish()
}

// speed notes the current speed; the next patch or progress publishes it.
func (s *Service) speed(id string, rate float64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if j := s.find(id); j != nil {
		j.Rate = rate
	}
}

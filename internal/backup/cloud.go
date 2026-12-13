package backup

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/sys/unix"

	"yesnas/internal/sharing"
)

// Cloud drives have no hard links, so remote is laid out like this:
//
//	latest/      newest content, can be opened and viewed directly
//	old/time/     files replaced or deleted by that backup
//	full/time/    each version of the "Full" mode
//	versions/    which files each version has
//	state.json.gz  the original file time for each file in latest, used to find changes
//
// A file in a version is in the earliest old after it; if there is none, it is in latest.
const (
	latest    = "latest"
	oldDir    = "old"
	fullDir   = "full"
	versDir   = "versions"
	stateFile = "state.json.gz"
	ext       = ".json.gz"
	linkExt   = ".rclonelink" // symbolic links are stored as small files

	batchFiles = 1000
	batchBytes = 512 << 20
)

type entry struct {
	Path string `json:"p"`
	Size int64  `json:"s"`
	Time int64  `json:"t"` // modification time of the original file, in nanoseconds
}

type manifest struct {
	Root  string  `json:"root"`
	Files []entry `json:"files"`
}

func (m manifest) index() map[string]entry {
	out := make(map[string]entry, len(m.Files))
	for _, e := range m.Files {
		out[nfc(e.Path)] = e
	}
	return out
}

// scan lists the files in dir to back up, with name prefixed to their names. unread are those without read permission; backups already there must not be treated as deleted.
func scan(ctx context.Context, dir, name string) (files []entry, unread []string, err error) {
	err = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		rel, _ := filepath.Rel(dir, p)
		full := path.Join(name, rel)
		if err != nil {
			if !errors.Is(err, fs.ErrNotExist) && !errors.Is(err, fs.ErrPermission) {
				return err // drive or network error; must not be counted as backed up
			}
			if errors.Is(err, fs.ErrPermission) {
				unread = append(unread, full)
			} else if rel == "." {
				return err
			}
			return nil
		}
		base := d.Name()
		if rel != "." && (base == ".yesnas-trash" || strings.HasPrefix(base, ".yesnas-upload-") || rel == ".snapshots" || rel == "lost+found") {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		link := d.Type()&fs.ModeSymlink != 0
		if d.IsDir() || !d.Type().IsRegular() && !link {
			return nil
		}
		i, err := d.Info()
		if err != nil {
			return nil // just deleted
		}
		if !utf8.ValidString(rel) || strings.ContainsAny(rel, "\r\n") || !link && unix.Access(p, unix.R_OK) != nil {
			unread = append(unread, full)
			return nil
		}
		if link {
			full += linkExt
		}
		files = append(files, entry{full, i.Size(), i.ModTime().UnixNano()})
		return nil
	})
	return files, unread, err
}

// stamps extracts the times from the names, oldest first.
func stamps(names []string) []int64 {
	out := []int64{}
	for _, n := range names {
		if t, err := time.Parse(stamp, strings.TrimSuffix(n, ext)); err == nil {
			out = append(out, t.UnixMilli())
		}
	}
	slices.Sort(out)
	return out
}

func newest(list []int64) int64 {
	if len(list) == 0 {
		return 0
	}
	return list[len(list)-1]
}

// after is the current time but always later than last: versions and old correspond by order.
func after(last int64) int64 {
	return max(time.Now().Truncate(time.Second).UnixMilli(), last+1000)
}

// tryCloud tries writing a small file and deleting it, and returns what was originally in dir.
func (s *Service) tryCloud(v *sharing.Volume, dir string) ([]string, error) {
	ctx, cancel := context.WithTimeout(s.ctx, 90*time.Second)
	defer cancel()
	c, err := s.dial(ctx, v, dir)
	if err != nil {
		return nil, err
	}
	defer c.close()
	names, err := c.names(ctx, "")
	if ctx.Err() != nil {
		return nil, errors.New("isn't responding")
	} else if err != nil {
		return nil, err
	}
	// use a different name each time: some cloud drives can't write a just-deleted file of the same name right away
	f, name := filepath.Join(c.tmp, "test"), fmt.Sprintf(".yesnas-test-%d", time.Now().UnixMilli())
	if err := os.WriteFile(f, []byte("YesNAS"), 0o600); err != nil {
		return nil, err
	}
	if err = c.put(ctx, f, name); err == nil {
		_, err = c.run(ctx, nil, "deletefile", "--retries-sleep", "2s", c.at(name))
	}
	if ctx.Err() != nil {
		return nil, errors.New("isn't responding")
	}
	return names, err
}

// origin is one backup item; dev is used to detect network storage disconnecting midway.
type origin struct {
	dir, name string
	dev       uint64
}

func (s *Service) toCloud(ctx context.Context, j Job, v *sharing.Volume, d Dest, devs []uint64, step progress) (result, error) {
	c, err := s.dial(ctx, v, d.home(j))
	if err != nil {
		return result{}, err
	}
	defer c.close()
	var srcs []origin
	for i, name := range unique(j.Srcs) {
		p := j.Srcs[i]
		if p == Sys {
			p = filepath.Join(c.tmp, "config")
			if err := os.Mkdir(p, 0o700); err != nil {
				return result{}, err
			}
			if err := s.Config(ctx, p); err != nil {
				return result{}, err
			}
		}
		srcs = append(srcs, origin{p, j.remote(i, name), devs[i]})
	}
	return c.backup(ctx, srcs, j.Mode, j.Versions, step)
}

func (c *cloud) backup(ctx context.Context, srcs []origin, mode string, keep int, step progress) (result, error) {
	want := map[string]entry{}
	from := map[string]origin{}
	var unread []string
	for _, x := range srcs {
		files, bad, err := scan(ctx, x.dir, x.name)
		if err != nil {
			return result{}, errors.New("Couldn't read " + x.name)
		}
		if x.dev != 0 && device(x.dir) != x.dev {
			return result{}, errors.New(x.name + " disconnected partway through")
		}
		for _, e := range files {
			want[nfc(e.Path)], from[nfc(e.Path)] = e, x
		}
		unread = append(unread, bad...)
	}
	// first see what the remote has
	var vers, archives, fulls []int64
	have, known := map[string]object{}, map[string]entry{}
	stateErr := error(nil)
	stampsIn := func(dir string, out *[]int64) func(*cloud) error {
		return func(c *cloud) error {
			names, err := c.names(ctx, dir)
			*out = stamps(names)
			return err
		}
	}
	ask := []func(*cloud) error{stampsIn(versDir, &vers), stampsIn(oldDir, &archives), stampsIn(fullDir, &fulls)}
	if mode != "full" {
		ask = append(ask, func(c *cloud) (err error) {
			have, err = c.list(ctx, latest)
			return err
		}, func(c *cloud) error {
			m, broken, err := c.load(ctx, stateFile)
			if known = m.index(); err != nil && !broken && !errors.Is(err, errMissing) {
				stateErr = err
			}
			return nil
		})
	}
	if err := c.together(ask...); err != nil {
		return result{}, err
	}
	if len(have) == 0 {
		known = map[string]entry{}
	} else if stateErr != nil {
		return result{}, stateErr
	}
	start := after(max(newest(vers), newest(archives)))
	root := latest
	if mode == "full" {
		root = path.Join(fullDir, folder(start))
	}

	// changed and extra ones
	var todo, gone []string
	total := int64(0)
	for _, k := range slices.Sorted(maps.Keys(want)) {
		e, r := want[k], have[k]
		if o := known[k]; r.path == "" || r.size >= 0 && r.size != e.Size || o.Size != e.Size || o.Time != e.Time {
			todo = append(todo, k)
			total += e.Size
		}
	}
	for k := range have {
		if _, ok := want[k]; !ok && !slices.ContainsFunc(unread, func(p string) bool { return inside(strings.TrimSuffix(k, linkExt), nfc(p)) }) {
			gone = append(gone, k)
		}
	}
	changed := mode == "full" || len(todo)+len(gone) > 0
	// when there are old versions, first move the files they need into old
	remove := func(keys []string) error {
		var list []string
		for _, k := range keys {
			if r := have[k]; r.path != "" {
				list = append(list, r.path)
			}
		}
		if mode == "inc" && len(vers) > 0 {
			if len(list) > 0 && newest(archives) != start {
				archives = append(archives, start)
			}
			many := "12" // just moving, no content transferred, so a few can go at once
			if c.single {
				many = "1"
			}
			return c.with(ctx, nil, list, "move", "--transfers", many, "--checkers", many, c.at(latest), c.at(oldDir, folder(start)))
		}
		return c.with(ctx, nil, list, "delete", c.at(latest))
	}
	if err := remove(gone); err != nil {
		return result{}, err
	}
	state := func() manifest {
		m := manifest{Root: root}
		for _, k := range slices.Sorted(maps.Keys(known)) {
			m.Files = append(m.Files, known[k])
		}
		return m
	}
	for _, k := range gone {
		delete(known, k)
	}

	done, saved := int64(0), time.Now()
	for len(todo) > 0 {
		// a batch from the same folder
		n, size, x := 0, int64(0), from[todo[0]]
		for n < len(todo) && n < batchFiles && from[todo[n]] == x && (n == 0 || size+want[todo[n]].Size <= batchBytes) {
			size += want[todo[n]].Size
			n++
		}
		batch := todo[:n]
		todo = todo[n:]
		if mode == "inc" && len(vers) > 0 {
			if err := remove(batch); err != nil {
				return result{}, err
			}
		}
		// on error some files may actually have been received: if the remote didn't have it before and now has it with the right size, don't send it again
		err := error(nil)
		for left, base, idle := batch, done, 0; ; {
			err = c.upload(ctx, x, root, left, want, func(b int64) {
				step(min(99, float64(base+b)*100/float64(max(total, 1))), base+b)
			})
			if err == nil || !soft(err) || !pause(ctx, 5*time.Second) {
				break
			}
			now, e := c.list(ctx, root)
			if e != nil {
				break
			}
			n := len(left)
			left = slices.DeleteFunc(slices.Clone(left), func(k string) bool {
				ok := (have[k].path == "" || mode == "inc" && len(vers) > 0) && now[k].path != "" && now[k].size == want[k].Size
				if ok {
					base += want[k].Size
				}
				return ok
			})
			if len(left) == 0 {
				err = nil
				break
			}
			if idle++; len(left) < n {
				idle = 0
			}
			if idle == 3 {
				break
			}
		}
		if err != nil {
			// record what in this batch has been transferred, so it needn't be resent next time; ones that already existed can't be told apart as new or old, so count them as not transferred
			if mode != "full" {
				ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second) // record even when stopping
				defer cancel()
				now, e := c.list(ctx, root)
				for _, k := range batch {
					if have[k].path == "" && now[k].path != "" && now[k].size == want[k].Size {
						known[k] = want[k]
					}
				}
				if e == nil {
					_ = c.save(ctx, stateFile, state())
				}
			}
			return result{}, err
		}
		for _, k := range batch {
			known[k] = want[k]
		}
		done += size
		if mode != "full" && len(todo) > 0 && time.Since(saved) > 2*time.Minute {
			if err := c.save(ctx, stateFile, state()); err != nil {
				return result{}, err
			}
			saved = time.Now()
		}
	}

	// list again and confirm all are there with the right sizes before counting it as a version
	now := have
	if changed {
		var err error
		if now, err = c.list(ctx, root); err != nil {
			return result{}, err
		}
	}
	for k, e := range want {
		r := now[k]
		if r.path != "" && (r.size < 0 || r.size == e.Size) {
			continue
		}
		x := from[k]
		rel := strings.TrimPrefix(e.Path, x.name+"/")
		i, err := os.Lstat(filepath.Join(x.dir, rel))
		if err != nil { // linkExt was appended to the link's name
			i, err = os.Lstat(filepath.Join(x.dir, strings.TrimSuffix(rel, linkExt)))
		}
		if err == nil && i.Size() == e.Size && i.ModTime().UnixNano() == e.Time {
			return result{}, fmt.Errorf("Verification failed: %s", e.Path)
		}
		delete(known, k) // deleted or modified during the backup; send again next time
	}
	m := state()
	m.Files = slices.DeleteFunc(m.Files, func(e entry) bool { return now[nfc(e.Path)].path == "" })
	ver := after(start - 1000)
	if mode == "full" {
		ver = start
	}
	last := []func(*cloud) error{func(c *cloud) error { return c.save(ctx, path.Join(versDir, folder(ver)+ext), m) }}
	if mode != "full" && changed {
		last = append(last, func(c *cloud) error { return c.save(ctx, stateFile, m) })
	}
	if err := c.together(last...); err != nil {
		return result{}, err
	}
	vers = append(vers, ver)
	if mode == "mirror" {
		keep = 1
	}
	cut := max(0, len(vers)-keep)
	past := vers[:cut]
	vers = slices.Clone(vers[cut:])
	if err := c.prune(ctx, past, vers, archives, fulls, mode); err != nil {
		slog.Warn("backup prune", "err", err)
	}
	kind := map[string]string{"inc": "Incremental", "full": "Full", "mirror": "Mirror"}[mode] // the web page translates the parts
	if mode == "inc" && len(have) == 0 {
		kind = "Full"
	}
	all := int64(0)
	for _, e := range m.Files {
		all += e.Size
	}
	note := summary(kind, uint64(total))
	if len(unread) > 0 {
		note += fmt.Sprintf(", %d unreadable", len(unread))
	}
	slices.Reverse(vers)
	return result{vers, note, uint64(all), uint64(total)}, nil
}

// upload transfers a batch of files.
func (c *cloud) upload(ctx context.Context, x origin, root string, batch []string, want map[string]entry, step func(int64)) error {
	var list []string
	for _, k := range batch {
		list = append(list, strings.TrimPrefix(want[k].Path, x.name+"/"))
	}
	// large files go chunk by chunk, and after each chunk the cloud drive must answer; the larger the chunk, the fewer the pauses
	args := []string{"copy", "--onedrive-chunk-size", "40M", "--drive-chunk-size", "32M", "--links", "--ignore-times", "--local-no-check-updated", "--retries", "1", x.dir, c.at(root, x.name)}
	return c.with(ctx, step, list, args...)
}

// prune cleans up what is no longer needed: expired versions past, unfinished full backups, and old that no version uses.
func (c *cloud) prune(ctx context.Context, past, keep, archives, fulls []int64, mode string) error {
	var errs []error
	for _, t := range past {
		_, err := c.run(ctx, nil, "deletefile", c.at(versDir, folder(t)+ext))
		errs = append(errs, err)
	}
	for _, t := range fulls {
		if !slices.Contains(keep, t) {
			errs = append(errs, c.purge(ctx, path.Join(fullDir, folder(t))))
		}
	}
	for _, t := range archives {
		if t <= keep[0] || mode == "mirror" {
			errs = append(errs, c.purge(ctx, path.Join(oldDir, folder(t))))
		}
	}
	return errors.Join(errs...)
}

// restore puts the contents of name in version ver into to: it overwrites files of the same name, doesn't delete extras, and doesn't download what is already identical.
func (c *cloud) restore(ctx context.Context, ver int64, name, to string, step progress) error {
	m, _, err := c.load(ctx, path.Join(versDir, folder(ver)+ext))
	if err != nil {
		return errors.New("Can't read this version")
	}
	need, total, found := map[string]entry{}, int64(0), false
	for _, e := range m.Files {
		rel, ok := strings.CutPrefix(e.Path, name+"/")
		if !ok {
			continue
		}
		if !filepath.IsLocal(rel) || strings.ContainsAny(rel, "\r\n") {
			return errors.New("The backup's file list is invalid")
		}
		found = true
		if i, err := os.Lstat(filepath.Join(to, rel)); err == nil && i.Mode().IsRegular() && i.Size() == e.Size && i.ModTime().UnixNano() == e.Time {
			continue
		}
		need[nfc(e.Path)] = e
		total += e.Size
	}
	if !found {
		return errors.New("This version doesn't contain " + name)
	}
	places := []string{m.Root}
	if m.Root == latest {
		names, err := c.names(ctx, oldDir)
		if err != nil {
			return err
		}
		places = nil
		for _, t := range stamps(names) {
			if t > ver {
				places = append(places, path.Join(oldDir, folder(t)))
			}
		}
		places = append(places, latest)
	}
	done := int64(0)
	links := map[string][]string{}
	for _, p := range places {
		if len(need) == 0 {
			break
		}
		have, err := c.list(ctx, p)
		if err != nil {
			return err
		}
		var list []string
		var got []entry
		size := int64(0)
		for k, e := range need {
			r := have[k]
			if r.path == "" || r.size >= 0 && r.size != e.Size {
				continue
			}
			delete(need, k)
			rel, ok := strings.CutPrefix(r.path, name+"/")
			if !ok {
				return errors.New("The backup's file list is invalid")
			}
			if strings.HasSuffix(rel, linkExt) {
				links[p] = append(links[p], rel)
				continue
			}
			list, got, size = append(list, rel), append(got, e), size+e.Size
		}
		slices.Sort(list)
		if err := c.download(ctx, p, name, to, list, func(b int64) { step(min(99, float64(done+b)*100/float64(max(total, 1))), done+b) }); err != nil {
			return err
		}
		done += size
		for _, e := range got { // some cloud drives don't store times
			t := time.Unix(0, e.Time)
			_ = os.Chtimes(filepath.Join(to, strings.TrimPrefix(e.Path, name+"/")), t, t)
		}
	}
	for p, list := range links { // links go last, so files aren't written elsewhere by following them
		if err := c.download(ctx, p, name, to, list, nil); err != nil {
			return err
		}
	}
	if len(need) > 0 {
		return fmt.Errorf("Everything else was restored, but %d files are missing from the backup", len(need))
	}
	return nil
}

func (c *cloud) download(ctx context.Context, place, name, to string, list []string, step func(int64)) error {
	return c.with(ctx, step, list, "copy", "--links", "--ignore-times", "--retries", "2", "--retries-sleep", "10s", c.at(place, name), to)
}

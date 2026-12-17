package webapps

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type moveJobs chan string

func (j moveJobs) BeginReport(_, name, detail string) (int64, func(float64, string), func(error)) {
	j <- name + " | " + detail
	return 1, func(_ float64, detail string) { j <- detail }, func(err error) {
		if err != nil {
			j <- "failed: " + err.Error()
		} else {
			j <- "done"
		}
	}
}

func TestFollowMoves(t *testing.T) {
	const id = "0c0d1076-ccdd-4fd9-9c17-b90d1078be94"
	moving := func(rest string) string {
		return `{"id":"` + id + `","label":"Photos","host_path":"/mnt/pool1/Photos","move":` + rest + `}`
	}
	run := moving(`{"files":3,"files_total":9,"bytes":5,"bytes_total":10,"paused":false,"error":""}`)
	for name, c := range map[string]struct {
		replies []string
		want    string
	}{
		"to the end": {[]string{run, moving("null")}, "3 / 9 files, done"},
		"held":       {[]string{moving(`{"files":3,"files_total":9,"paused":true}`), moving("null")}, "Paused, done"},
		"refused":    {[]string{run, moving(`{"files":3,"files_total":9,"paused":true,"error":"` + "\u65b0\u4f4d\u7f6e\u6ca1\u6709\u7a7a\u95f4\u4e86" + `"}`)}, "3 / 9 files, failed: The new location has no space left"},
		"removed":    {[]string{""}, "done"},
	} {
		n := 0
		app := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if n >= len(c.replies) {
				t.Error(name, "asked again")
				n--
			}
			_, _ = w.Write([]byte("[" + c.replies[n] + "]"))
			n++
		}))
		jobs := make(moveJobs, 20)
		s := &Service{Jobs: jobs, ctx: context.Background()}
		_, step, end := jobs.BeginReport("", "", "")
		<-jobs
		end(s.followMove(t.Context(), App{Upstream: app.URL}, "ann", id, step, time.Millisecond))
		app.Close()
		close(jobs)
		var got []string
		for x := range jobs {
			got = append(got, x)
		}
		if strings.Join(got, ", ") != c.want {
			t.Error(name, got)
		}
	}

	// one task per move, also when the list is read again and again
	gone := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("[]")) }))
	defer gone.Close()
	jobs := make(moveJobs, 20)
	s := &Service{Jobs: jobs, ctx: context.Background(), running: map[string]bool{}}
	app := App{ID: "photos", Upstream: gone.URL}
	s.followMoves(app, "ann", []byte(moving("null")))
	s.followMoves(app, "ann", []byte(moving(`{"paused":true}`)))
	s.followMoves(app, "ann", []byte("{}"))
	s.running["move\x00photos\x00ann\x00"+id] = true
	s.followMoves(app, "ann", []byte(run))
	if len(jobs) != 0 {
		t.Error(<-jobs)
	}
	clear(s.running)
	s.followMoves(app, "ann", []byte("["+run+"]"))
	if a, b := <-jobs, <-jobs; a != "Move Photos | To /mnt/pool1" || b != "done" {
		t.Error(a, b)
	}
}

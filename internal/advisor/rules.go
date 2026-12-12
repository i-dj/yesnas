package advisor

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

// Without an AI, the status report is written by fixed rules; the data is the same as what the AI gets.

type ruleFacts struct {
	ThisWeek *struct {
		Hours   float64 `json:"online_hours"`
		CPU     float64 `json:"cpu_avg_percent"`
		TempMax float64 `json:"temp_max"`
		Hot     float64 `json:"hours_over_90_degrees"`
	} `json:"this_week"`
	Pools []struct {
		Name, Size, Free, Doing string
		Degraded                bool
		CheckOK                 *bool `json:"check_ok"`
	} `json:"pools"`
	Disks []struct {
		Bay             any
		System          bool
		Score           *int `json:"health_score"`
		Warning, Failed bool
		Life            *int `json:"life_left_percent"`
	} `json:"disks"`
	Backups []struct {
		Name   string
		Paused bool
		Runs   int `json:"recent_runs"`
		Fails  int `json:"recent_failures"`
	} `json:"backups"`
	Containers []struct {
		Name, State, Reason string
		Restarts            int
		Exit                int `json:"exit_code"`
	} `json:"containers"`
	Problems []struct {
		Level, Source, Message, Last string
		Times                        int
	} `json:"problems"`
}

func gb(s string) float64 {
	var n float64
	fmt.Sscanf(s, "%f", &n)
	return n
}

func rules(facts any, at int64) Week {
	var f ruleFacts
	if b, err := json.Marshal(facts); err == nil {
		_ = json.Unmarshal(b, &f)
	}
	var points []Point
	add := func(level, title, text, goTo string) { points = append(points, Point{level, title, text, goTo}) }
	var fine []string

	if u := f.ThisWeek; u != nil && u.TempMax > 0 {
		switch {
		case u.TempMax >= 95 || u.Hot >= 1:
			add("bad", "Processor overheating", fmt.Sprintf("Peaked at %.1f°C and spent %.1f hours above 90°C. Check the fans and airflow, and run long tasks at night or when idle.", u.TempMax, u.Hot), "tasks")
		case u.TempMax >= 85:
			add("warn", "Processor running hot", fmt.Sprintf("Peaked at %.1f°C. Keep an eye on the fans and airflow.", u.TempMax), "")
		default:
			fine = append(fine, "Temperature")
		}
	}

	poolsOK, free := len(f.Pools) > 0, 0.0
	for _, p := range f.Pools {
		size, left := gb(p.Size), gb(p.Free)
		free += left
		switch {
		case p.Degraded:
			poolsOK = false
			add("bad", "Storage pool degraded", p.Name+" is missing a drive or has a drive error. If another drive fails, data will be lost. Fix it in Storage pools soon.", "pools")
		case p.CheckOK != nil && !*p.CheckOK:
			poolsOK = false
			add("bad", "Storage pool scrub found errors", p.Name+" found errors in its last scrub. See Storage pools for details.", "pools")
		case size > 0 && left/size < 0.1:
			poolsOK = false
			add("bad", "Almost out of space", fmt.Sprintf("%s has only %.0f GB left. Free up some files or add a drive.", p.Name, left), "space")
		case size > 0 && left/size < 0.2:
			poolsOK = false
			add("warn", "Running low on space", fmt.Sprintf("%s has %.0f GB left. Take a look at Space analysis.", p.Name, left), "space")
		}
	}

	disksOK := 0
	for _, d := range f.Disks {
		name := fmt.Sprintf("Drive %v", d.Bay)
		if d.System {
			name = "System drive"
		}
		switch {
		case d.Failed:
			add("bad", "Drive failure", name+" failed its self-test. Back up your data and replace it soon.", "disks")
		case d.Warning || d.Score != nil && *d.Score < 70:
			add("warn", "Drive warning", name+" has a low health score. See Drives for details.", "disks")
		case d.Life != nil && *d.Life < 10:
			add("warn", "Drive nearing end of life", fmt.Sprintf("%s has %d%% of its life left. Plan to replace it.", name, *d.Life), "disks")
		default:
			disksOK++
		}
	}

	runs, fails := 0, 0
	for _, b := range f.Backups {
		runs, fails = runs+b.Runs, fails+b.Fails
		switch {
		case b.Fails > 0 && b.Fails == b.Runs:
			add("bad", "Backup keeps failing", fmt.Sprintf("The last %[2]d runs of \"%[1]s\" all failed. Check Backup for the reason.", b.Name, b.Fails), "backup")
		case b.Fails > 0:
			add("warn", "Some backups failed", fmt.Sprintf("\"%[1]s\" failed %[3]d of its last %[2]d runs.", b.Name, b.Runs, b.Fails), "backup")
		case b.Paused:
			add("warn", "Backup paused", fmt.Sprintf("\"%s\" is paused and won't back up automatically.", b.Name), "backup")
		}
	}

	var restart, stopped []string
	for _, c := range f.Containers {
		if c.Restarts >= 3 && c.State != "running" { // cumulative count; running now means it has recovered on its own
			restart = append(restart, fmt.Sprintf("%s restarted %d times%s", c.Name, c.Restarts, because(c.Reason)))
		} else if c.State == "exited" && !slices.Contains([]int{0, 137, 143}, c.Exit) {
			stopped = append(stopped, c.Name+because(c.Reason))
		}
	}
	if len(restart) > 0 {
		add("warn", "Containers keep restarting", strings.Join(restart[:min(len(restart), 2)], "; ")+".", "containers")
	}
	if len(stopped) > 0 {
		add("warn", "Containers stopped with errors", strings.Join(stopped[:min(len(stopped), 2)], "; ")+".", "containers")
	}

	// errors in the log: say only the most frequent one per source
	seen := map[string]bool{}
	for _, p := range f.Problems {
		if p.Level != "error" || p.Times < 2 || seen[p.Source] || len(seen) >= 2 { // ones that happened only once are mostly one-offs
			continue
		}
		seen[p.Source] = true
		add("warn", p.Source+" errors", fmt.Sprintf("%s. %d times, most recently %s.", brief(p.Message), p.Times, p.Last), "logs")
	}

	var good []string
	if disksOK > 0 && disksOK == len(f.Disks) {
		good = append(good, fmt.Sprintf("All %d drives are healthy", disksOK))
	}
	if runs > 0 && fails == 0 {
		good = append(good, fmt.Sprintf("%d backup runs with no failures", runs))
	}
	if poolsOK {
		good = append(good, fmt.Sprintf("%.0f GB left in storage pools", free))
	}
	slices.SortStableFunc(points, func(a, b Point) int { return rank(a.Level) - rank(b.Level) })
	points = points[:min(len(points), 5)]
	if len(good) > 0 {
		points = append(points, Point{"ok", "Everything else is fine", strings.Join(good, ", ") + ".", ""})
	}

	w := Week{At: at, By: "rules", Points: points}
	bad, warn := 0, 0
	for _, p := range points {
		bad, warn = bad+b2i(p.Level == "bad"), warn+b2i(p.Level == "warn")
	}
	switch {
	case bad > 0:
		w.Title = points[0].Title + ", needs attention"
	case warn > 0:
		w.Title = fmt.Sprintf("Mostly fine, %d things to watch", warn)
	default:
		w.Title = "Everything is fine"
	}
	if u := f.ThisWeek; u != nil {
		w.Summary = fmt.Sprintf("Online %.0f hours in the past 7 days, average processor usage %.0f%%, peak %.1f°C.", u.Hours, u.CPU, u.TempMax)
	}
	switch {
	case bad > 0 && warn > 0:
		w.Summary += fmt.Sprintf("%d need immediate attention, %d to watch.", bad, warn)
	case bad > 0:
		w.Summary += fmt.Sprintf("%d need immediate attention.", bad)
	case warn > 0:
		w.Summary += fmt.Sprintf("%d things to watch.", warn)
	default:
		w.Summary += "No problems found."
	}
	if len(points) == 0 {
		w.Points = []Point{{"ok", "No data", "No data for this week yet.", ""}}
	}
	return w
}

func rank(level string) int { return map[string]int{"bad": 0, "warn": 1, "ok": 2}[level] }

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

// brief is the first half of a log line, with details in parentheses removed, truncated if too long.
func brief(msg string) string {
	if i := strings.IndexAny(msg, "(\uff08"); i > 0 { // ASCII or full-width parenthesis
		msg = msg[:i]
	}
	msg = strings.TrimRight(strings.TrimSpace(msg), ".,")
	if r := []rune(msg); len(r) > 40 {
		msg = string(r[:40]) + "…"
	}
	return msg
}

func because(reason string) string {
	if reason == "" {
		return ""
	}
	return ". Reason: " + reason
}

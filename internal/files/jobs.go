package files

import "yesnas/internal/tasks"

// Jobs registers background tasks.
type Jobs interface {
	BeginProgress(source, name, detail string) (step func(pct float64), end func(error))
	BeginGate(source, name, detail string) (step func(pct float64), g *tasks.Gate, end func(error))
	Track(source string, running []tasks.Progress, settle func(key string, start int64) error)
}

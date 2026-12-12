package backup

import (
	"slices"

	"yesnas/internal/i18n"
)

// JobsIn translates the notes in the pushed backup jobs into lang. The note of a success is left as it is:
// the web page splits it on ", " and translates the parts.
func JobsIn(lang string, list []Job) []Job {
	if lang != i18n.Zh {
		return list
	}
	list = slices.Clone(list)
	for i := range list {
		j := &list[i]
		j.Dests = slices.Clone(j.Dests)
		for k := range j.Dests {
			if d := &j.Dests[k]; d.State != "ok" {
				d.Note = i18n.T(lang, d.Note)
			}
		}
		j.Runs = slices.Clone(j.Runs)
		for k := range j.Runs {
			if r := &j.Runs[k]; r.State != "ok" {
				r.Note = i18n.T(lang, r.Note)
			}
		}
	}
	return list
}

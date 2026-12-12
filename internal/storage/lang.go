package storage

import (
	"slices"
	"strings"

	"yesnas/internal/i18n"
)

// Drives, storage pools and mounts in pushes and API replies are translated to the viewer's language. The pool level (single drive etc.) is compared by the web page and is not translated.

// defaultName is a name the system gave (system drive, encrypted partition, EXT4 partition); names the user chose are not translated
func defaultName(name string) bool {
	return name == "System drive" || name == "Encrypted partition" || strings.HasSuffix(name, " partition")
}

// LayoutIn translates the human-readable text in l to lang: what is being done, reasons, drive warnings and existing contents, and system-given storage pool names.
func LayoutIn(lang string, l Layout) Layout {
	if lang != i18n.Zh {
		return l
	}
	l.Disks, l.Pools = slices.Clone(l.Disks), slices.Clone(l.Pools)
	for i := range l.Pools {
		p := &l.Pools[i]
		p.Doing, p.Why = i18n.T(lang, p.Doing), i18n.T(lang, p.Why)
		if defaultName(p.Name) {
			p.Name = i18n.T(lang, p.Name)
		}
	}
	for i := range l.Disks {
		d := &l.Disks[i]
		if d.Smart != nil {
			s := *d.Smart
			s.Warn = i18n.T(lang, s.Warn)
			d.Smart = &s
		}
		if d.Old != nil {
			o := *d.Old
			o.What = i18n.T(lang, o.What)
			d.Old = &o
		}
	}
	return l
}

// VolumesIn translates system-given mount names (system drive etc.) to lang
func VolumesIn(lang string, list []Volume) []Volume {
	if lang != i18n.Zh {
		return list
	}
	list = slices.Clone(list)
	for i := range list {
		if defaultName(list[i].Name) {
			list[i].Name = i18n.T(lang, list[i].Name)
		}
	}
	return list
}

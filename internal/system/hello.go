package system

import (
	"cmp"
	"context"
	"os"
	"strings"

	"yesnas/internal/update"
)

// about describes this device to the release center.
func (s *Service) about(ctx context.Context) update.About {
	s.loadRelease(ctx)
	s.rel.mu.Lock()
	channel := "stable"
	if s.rel.prefs.Beta {
		channel = "beta"
	}
	s.rel.mu.Unlock()
	lang := ""
	if s.Lang != nil {
		lang = s.Lang(ctx)
	}
	return update.About{
		Channel:  channel,
		Lang:     cmp.Or(lang, systemLang()),
		Timezone: zoneName(),
		OS:       fromFile("/etc/os-release", "PRETTY_NAME"),
		Model:    model(),
	}
}

// systemLang is the system's language, such as zh-CN; empty when it is not set.
func systemLang() string {
	v := cmp.Or(os.Getenv("LANG"), fromFile("/etc/default/locale", "LANG"), fromFile("/etc/locale.conf", "LANG"))
	v, _, _ = strings.Cut(v, ".")
	if v == "C" || v == "POSIX" {
		return ""
	}
	return strings.ReplaceAll(v, "_", "-")
}

func zoneName() string {
	to, err := os.Readlink("/etc/localtime")
	if err != nil {
		return ""
	}
	_, name, _ := strings.Cut(to, "zoneinfo/")
	return name
}

// fromFile reads a KEY="value" line.
func fromFile(path, key string) string {
	data, _ := os.ReadFile(path)
	for line := range strings.Lines(string(data)) {
		if v, ok := strings.CutPrefix(strings.TrimSpace(line), key+"="); ok {
			return strings.Trim(v, `"'`)
		}
	}
	return ""
}

package httpx

import (
	"net"
	"net/http"
	"strings"

	"yesnas/internal/i18n"
)

// Guard blocks requests from other websites:
//   - cross-site write operations (CSRF) are judged by the standard library using Sec-Fetch-Site / Origin;
//   - only access by IP, LAN host name, or a domain approved by allowed is accepted, to stop external domains resolving to this machine (DNS rebinding).
func Guard(allowed func(host string) bool, next http.Handler) http.Handler {
	next = http.NewCrossOriginProtection().Handler(next)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !localHost(r.Host, allowed) {
			Fail(w, http.StatusMisdirectedRequest, "unknown host, add it to YESNAS_HOSTS")
			return
		}
		h := w.Header()
		h.Set(i18n.Header, i18n.Lang(r)) // httpx.Fail translates by it
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "same-origin")
		next.ServeHTTP(w, r)
	})
}

func localHost(hostport string, allowed func(string) bool) bool {
	host := hostport
	if h, _, err := net.SplitHostPort(hostport); err == nil {
		host = h
	}
	host = strings.ToLower(strings.Trim(host, "[]"))
	return net.ParseIP(host) != nil ||
		host != "" && !strings.Contains(host, ".") ||
		strings.HasSuffix(host, ".local") ||
		allowed(host)
}

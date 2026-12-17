package auth

import (
	"context"
	"net/http"
	"regexp"
)

// appCalls are the endpoints an embedded app's server calls itself. It has no session; the handler checks the app's token.
// Matched on the escaped path, so it can't differ from what the router sees.
var appCalls = regexp.MustCompile(`^/api/v1/webapps/[a-z0-9-]+/(sources/check|home)$`)

func appCall(r *http.Request) bool {
	return r.Method == http.MethodPost && appCalls.MatchString(r.URL.EscapedPath())
}

// ActAs returns a context that sees the same files as the named user does after signing in; ok is false when there is no such
// user or the account is turned off. The caller must have made sure it may act for this user.
func (s *Service) ActAs(ctx context.Context, name string) (out context.Context, ok bool, err error) {
	if name == "" || len(name) > 200 {
		return ctx, false, nil
	}
	u, err := s.store.find(ctx, name)
	if err != nil || u.id == 0 || !u.on {
		return ctx, false, err
	}
	return filesOf(ctx, u.name, u.role, s.Effective(u.id, u.role, u.perm)), true, nil
}

// filesOf is scope, with no folders at all for someone who can't use Files.
func filesOf(ctx context.Context, name, role string, perm Perm) context.Context {
	if role != Admin && perm.Apps["files"] < View {
		return context.WithValue(context.WithValue(ctx, nameKey{}, name), pathKey{}, []Folder{})
	}
	return scope(ctx, name, role, perm)
}

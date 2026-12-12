package sharing

import (
	"cmp"
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"os"
	"path"
	"slices"
	"strings"

	"yesnas/internal/i18n"
)

// page lists the contents when a folder is opened in a browser, with click-through and download; returns false when it is not a folder.
func (t tree) page(w http.ResponseWriter, r *http.Request) bool {
	name := strings.TrimPrefix(r.URL.Path, davPrefix)
	st, err := t.Stat(r.Context(), name)
	if err != nil || !st.IsDir() {
		return false
	}
	if !strings.HasSuffix(r.URL.Path, "/") {
		http.Redirect(w, r, (&url.URL{Path: r.URL.Path + "/"}).EscapedPath(), http.StatusFound)
		return true
	}
	lang := i18n.Lang(r)
	f, err := t.OpenFile(r.Context(), name, os.O_RDONLY, 0)
	if err != nil {
		http.Error(w, i18n.T(lang, "You don't have permission to open this folder"), http.StatusForbidden)
		return true
	}
	defer f.Close()
	list, err := f.Readdir(0)
	if err != nil {
		http.Error(w, i18n.T(lang, "You don't have permission to open this folder"), http.StatusForbidden)
		return true
	}
	type row struct {
		Name, Link, Size, Time string
		Dir                    bool
	}
	type crumb struct{ Name, Link string }
	top := i18n.T(lang, "Shared folders")
	out := struct {
		Lang, Title, Note, Name, Modified, Size, Empty, Count string
		Crumbs                                                []crumb
		Rows                                                  []row
	}{
		Lang:     "zh-CN",
		Title:    top,
		Note:     i18n.T(lang, "You can view and download files here. To upload or make changes, connect to this address in Finder (⌘K) or another WebDAV app."),
		Name:     i18n.T(lang, "Name"),
		Modified: i18n.T(lang, "Modified"),
		Size:     i18n.T(lang, "Size"),
		Empty:    i18n.T(lang, "This folder is empty"),
		Crumbs:   []crumb{{top, davPrefix + "/"}},
	}
	if lang == i18n.En {
		out.Lang = "en"
	}
	// the user's own personal folder is at the top level; its name is made up by the program and shown per language; links stay as before
	shown := func(depth int, n string) string {
		if depth == 0 && n == personalName {
			return i18n.T(lang, n)
		}
		return n
	}
	link := davPrefix
	depth := 0
	for _, part := range strings.Split(strings.Trim(path.Clean("/"+name), "/"), "/") {
		if part == "" {
			continue
		}
		link += "/" + url.PathEscape(part)
		out.Crumbs = append(out.Crumbs, crumb{shown(depth, part), link + "/"})
		out.Title = shown(depth, part)
		depth++
	}
	out.Crumbs[len(out.Crumbs)-1].Link = "" // the current level needs no click
	slices.SortFunc(list, func(a, b os.FileInfo) int {
		if a.IsDir() != b.IsDir() {
			if a.IsDir() {
				return -1
			}
			return 1
		}
		return cmp.Compare(strings.ToLower(a.Name()), strings.ToLower(b.Name()))
	})
	for _, i := range list {
		if strings.HasPrefix(i.Name(), ".") {
			continue
		}
		x := row{Name: shown(depth, i.Name()), Link: "./" + url.PathEscape(i.Name()), Time: i.ModTime().Format("2006-01-02 15:04"), Dir: i.IsDir()}
		if x.Dir {
			x.Link += "/"
		} else {
			x.Size = human(i.Size())
		}
		out.Rows = append(out.Rows, x)
	}
	out.Count = i18n.T(lang, fmt.Sprintf("%d items", len(out.Rows)))
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	// this page is written by us and has no scripts, so it does not need the sandbox: with the sandbox every folder click counts as a different site and the browser clears the screen first, which looks like a flash
	w.Header().Set("Content-Security-Policy", "default-src 'none'; img-src 'self'; style-src 'unsafe-inline'; frame-ancestors 'none'")
	_ = davPage.Execute(w, out)
	return true
}

func human(n int64) string {
	v, unit := float64(n), "B"
	for _, u := range []string{"KB", "MB", "GB", "TB"} {
		if v < 1000 {
			break
		}
		v, unit = v/1000, u
	}
	if unit == "B" || v >= 100 {
		return fmt.Sprintf("%.0f %s", v, unit)
	}
	return fmt.Sprintf("%.1f %s", v, unit)
}

// No scripts allowed, see the Content-Security-Policy in serve. Looks the same as the web file page
var davPage = template.Must(template.New("").Parse(`<!DOCTYPE html>
<html lang="{{.Lang}}"><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><meta name="color-scheme" content="dark">
<title>{{.Title}} · YesNAS</title>
<style>
*{box-sizing:border-box}
html{background:#0a0b0f}body{margin:0;background:#0a0b0f;color:#edeef0;font:14px/1.5 Inter,-apple-system,"PingFang SC","Helvetica Neue",sans-serif;-webkit-font-smoothing:antialiased}
a{color:inherit;text-decoration:none}
.wrap{max-width:1600px;margin:0 auto;padding:0 32px}
header{border-bottom:1px solid #1d2027}
header .wrap{display:flex;align-items:center;gap:10px;height:56px}
header svg{width:28px;height:28px}
header b{font-size:14px;font-weight:600;letter-spacing:.02em}
h1{margin:32px 0 4px;font-size:28px;font-weight:600;letter-spacing:-.02em;overflow-wrap:anywhere}
.note{margin:0 0 24px;color:#959ba6;font-size:13px}
.card{border:1px solid #1f222a;border-radius:10px;background:#121419;overflow:hidden;margin-bottom:48px}
.head{display:flex;align-items:center;gap:16px;height:56px;padding:0 20px;border-bottom:1px solid #1f222a}
.crumbs{display:flex;flex:1;min-width:0;align-items:center;gap:6px;font-size:15px;font-weight:500;white-space:nowrap;overflow:hidden}
.crumbs a{color:#959ba6}.crumbs a:hover{color:#edeef0}.crumbs span{color:#6f7582}.crumbs em{font-style:normal;overflow:hidden;text-overflow:ellipsis}
table{width:100%;border-collapse:collapse;table-layout:fixed}
th{height:44px;padding:0 20px;text-align:left;font-size:13px;font-weight:400;color:#959ba6;border-bottom:1px solid #1f222a}
td{height:52px;padding:0 20px;border-bottom:1px solid #1f222a;font-size:13px;color:#959ba6;white-space:nowrap}
tr:last-child td{border-bottom:0}
tbody tr:hover{background:#16181e}
td a{display:flex;align-items:center;gap:12px;color:#edeef0;font-size:14px;min-width:0}
td a span{overflow:hidden;text-overflow:ellipsis}
td svg{flex:none;width:28px;height:28px}
.num{text-align:right;font-family:"JetBrains Mono",ui-monospace,Menlo,monospace;font-size:12px}
.w-t{width:180px}.w-s{width:120px}
.empty{padding:64px 20px;text-align:center;color:#959ba6}
.foot{display:flex;height:44px;align-items:center;padding:0 20px;border-top:1px solid #1f222a;font-size:12px;color:#959ba6}
@media(max-width:640px){.wrap{padding:0 20px}.w-t,.t{display:none}h1{margin-top:20px}}
</style>
<header><div class="wrap"><svg viewBox="0 0 64 64" aria-hidden="true"><rect width="64" height="64" rx="15" fill="#EDEEF0"/><rect x="16" y="18" width="32" height="7" rx="3.5" fill="#0B0C0E"/><rect x="16" y="28.5" width="32" height="7" rx="3.5" fill="#0B0C0E"/><rect x="16" y="39" width="20" height="7" rx="3.5" fill="#0B0C0E"/><circle cx="44.5" cy="42.5" r="3.5" fill="#4C8DFF"/></svg><b>YesNAS</b></div></header>
<main class="wrap">
<h1>{{.Title}}</h1>
<p class="note">{{.Note}}</p>
<div class="card">
<div class="head"><div class="crumbs">{{range $i, $c := .Crumbs}}{{if $i}}<span>/</span>{{end}}{{if $c.Link}}<a href="{{$c.Link}}">{{$c.Name}}</a>{{else}}<em>{{$c.Name}}</em>{{end}}{{end}}</div></div>
{{if .Rows}}<table><thead><tr><th>{{.Name}}</th><th class="w-t">{{.Modified}}</th><th class="w-s num">{{.Size}}</th></tr></thead><tbody>
{{range .Rows}}<tr><td><a href="{{.Link}}">{{if .Dir}}<svg viewBox="0 0 40 36"><path d="M3 8a4 4 0 0 1 4-4h8.2a4 4 0 0 1 2.9 1.2L20.6 8H33a4 4 0 0 1 4 4v3H3z" fill="#3f79c9"/><rect x="3" y="11" width="34" height="22" rx="4" fill="#5b9bea"/></svg>{{else}}<svg viewBox="0 0 32 36"><path d="M4 5a3 3 0 0 1 3-3h12l9 9v20a3 3 0 0 1-3 3H7a3 3 0 0 1-3-3z" fill="#e6e8ec"/><path d="M19 2l9 9h-6a3 3 0 0 1-3-3z" fill="#b4bac5"/></svg>{{end}}<span>{{.Name}}</span></a></td><td class="t">{{.Time}}</td><td class="num">{{if .Dir}}—{{else}}{{.Size}}{{end}}</td></tr>
{{end}}</tbody></table>{{else}}<div class="empty">{{.Empty}}</div>{{end}}
<div class="foot">{{.Count}}</div>
</div>
</main>
</html>
`))

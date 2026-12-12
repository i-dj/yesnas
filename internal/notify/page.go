package notify

// All sent emails share one look: gray background, white card, black, white and gray, consistent with account emails.

import (
	_ "embed"
	htmlpkg "html"
	"strings"

	"yesnas/internal/i18n"
)

// Brand is the name shown in emails and pushes
const Brand = "YesNAS"

// logo uses an embedded image, so recipients can see it even outside the home network
//
//go:embed logo.png
var logo []byte

// Site returns the web page's address; the email gets an "Open YesNAS" button, and none if empty
var Site func() string

// page is the content of an email
type page struct {
	Lang         string // language of the fixed text in the email; empty means Chinese
	Title        string
	Tone         string      // bad / warn, a red or orange dot before the title
	Lines        []string    // body, one paragraph per line
	Hint         string      // how to handle it, with a vertical line on the left
	Rows         [][2]string // gray information block: name, value
	Button, Link string
}

const (
	font = `-apple-system,BlinkMacSystemFont,'SF Pro Text','Segoe UI','PingFang SC','Microsoft YaHei',sans-serif`
	ink  = "#1d1d1f"
	sub  = "#6e6e73"
	mute = "#86868b"
	line = "#ebebed"
)

func (p page) html() string {
	e := htmlpkg.EscapeString
	var b strings.Builder
	b.WriteString(`<!DOCTYPE html><html><head><meta name="color-scheme" content="light"></head><body style="margin:0;padding:0;background:#f5f5f7">` +
		`<table width="100%" cellpadding="0" cellspacing="0" style="background:#f5f5f7;font-family:` + font + `;-webkit-font-smoothing:antialiased"><tr><td align="center" style="padding:48px 16px">` +
		`<table width="100%" cellpadding="0" cellspacing="0" style="max-width:520px">` +
		`<tr><td style="padding:0 8px 24px"><table cellpadding="0" cellspacing="0"><tr><td><img src="cid:logo" width="32" height="32" alt="" style="display:block;border-radius:8px"></td>` +
		`<td style="padding-left:10px;font-size:16px;font-weight:600;color:` + ink + `;letter-spacing:-.2px">` + Brand + `</td></tr></table></td></tr>` +
		`<tr><td style="background:#ffffff;border-radius:18px;padding:36px">`)
	dot := map[string]string{"bad": "#fca5a5", "warn": "#fdba74"}[p.Tone]
	b.WriteString(`<h1 style="margin:0;font-size:24px;line-height:1.3;font-weight:700;color:` + ink + `;letter-spacing:-.4px">`)
	if dot != "" {
		b.WriteString(`<span style="display:inline-block;width:10px;height:10px;border-radius:5px;background:` + dot + `;vertical-align:middle;margin:-3px 10px 0 0"></span>`)
	}
	b.WriteString(e(p.Title) + `</h1>`)
	for _, l := range p.Lines {
		if l = strings.TrimSpace(l); l != "" {
			b.WriteString(`<p style="margin:12px 0 0;font-size:15px;line-height:1.6;color:` + sub + `">` + e(l) + `</p>`)
		}
	}
	if p.Hint != "" {
		b.WriteString(`<p style="margin:20px 0 0;padding-left:12px;border-left:2px solid ` + ink + `;font-size:13px;line-height:1.6;color:#424245">` + e(p.Hint) + `</p>`)
	}
	if len(p.Rows) > 0 {
		b.WriteString(`<table width="100%" cellpadding="0" cellspacing="0" style="margin-top:24px;background:#f5f5f7;border-radius:12px"><tr><td style="padding:2px 20px"><table width="100%" cellpadding="0" cellspacing="0">`)
		for i, r := range p.Rows {
			top := ""
			if i > 0 {
				top = "border-top:1px solid " + line + ";"
			}
			b.WriteString(`<tr><td style="padding:12px 0;` + top + `font-size:13px;color:` + mute + `;white-space:nowrap;vertical-align:top">` + e(r[0]) + `</td>` +
				`<td style="padding:12px 0 12px 16px;` + top + `font-size:14px;color:` + ink + `;text-align:right;word-break:break-all">` + e(r[1]) + `</td></tr>`)
		}
		b.WriteString(`</table></td></tr></table>`)
	}
	if p.Link != "" {
		b.WriteString(`<table cellpadding="0" cellspacing="0" style="margin-top:28px"><tr><td style="background:` + ink + `;border-radius:980px">` +
			`<a href="` + e(p.Link) + `" style="display:inline-block;padding:11px 24px;font-size:14px;font-weight:500;color:#ffffff;text-decoration:none">` + e(p.Button) + ` &rsaquo;</a></td></tr></table>`)
	}
	b.WriteString(`</td></tr><tr><td align="center" style="padding:24px 8px 0;font-size:12px;line-height:1.8;color:` + mute + `">` + e(i18n.F(p.Lang, "This email was sent automatically by your %s. Please don't reply.", Brand)) + `<br>` +
		`<a href="https://yesnas.com" style="color:` + mute + `;text-decoration:underline">yesnas.com</a></td></tr></table></td></tr></table></body></html>`)
	return b.String()
}

// text is the plain text version
func (p page) text() string {
	var b strings.Builder
	b.WriteString(p.Title + "\n\n")
	for _, l := range p.Lines {
		if l = strings.TrimSpace(l); l != "" {
			b.WriteString(l + "\n")
		}
	}
	if p.Hint != "" {
		b.WriteString("\n" + p.Hint + "\n")
	}
	if len(p.Rows) > 0 {
		b.WriteString("\n")
		for _, r := range p.Rows {
			b.WriteString(r[0] + p.colon() + r[1] + "\n")
		}
	}
	if p.Link != "" {
		b.WriteString("\n" + p.Button + p.colon() + p.Link + "\n")
	}
	b.WriteString("\n—— " + Brand + " · https://yesnas.com\n")
	return b.String()
}

// colon is the colon between a name and a value
func (p page) colon() string {
	if p.Lang == i18n.Zh {
		return "\uff1a" // full-width colon
	}
	return ": "
}

// link is the address of the "Open YesNAS" button
func link() string {
	if Site == nil {
		return ""
	}
	return Site()
}

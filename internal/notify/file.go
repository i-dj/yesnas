package notify

// Send email with the sender mailbox in the notification settings: send a file as an attachment, or send a web-format email.

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"maps"
	"mime"
	"net/mail"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"yesnas/internal/i18n"
	"yesnas/internal/steady"
)

// MaxFile is the attachment size limit; common mailboxes accept at most 25 MB, and encoding makes it a third larger.
const MaxFile = 18 << 20

const mostTo = 20

func (s *Service) SendFile(ctx context.Context, path, to, note string) error {
	m := s.config().Mail
	if m.Pass == "" {
		return errors.New("Set up a sender email first")
	}
	list, err := mail.ParseAddressList(strings.NewReplacer("\uff0c", ",", "\uff1b", ",", ";", ",", "\u3001", ",").Replace(to))
	if err != nil || len(list) == 0 {
		return errors.New("Invalid recipient email")
	}
	if len(list) > mostTo {
		return fmt.Errorf("Up to %d recipients", mostTo)
	}
	from, err := m.from()
	if err != nil {
		return err
	}
	st, err := os.Stat(path)
	switch {
	case err != nil:
		return errors.New("The file doesn't exist")
	case !st.Mode().IsRegular():
		return errors.New("Only files can be sent")
	case st.Size() > MaxFile:
		return errors.New("Files over 18 MB can't be sent by email. Use a share link instead.")
	}
	f, err := steady.Open(path)
	if err != nil {
		return errors.New("No permission to read this file")
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, MaxFile+1))
	if err != nil || len(data) > MaxFile {
		return errors.New("Couldn't read the file")
	}
	return m.deliver(ctx, from, list, attach(from, list, filepath.Base(path), note, data, s.config().Lang), 5*time.Minute)
}

// MailReady means the sender mailbox is set up and email can be sent
func (s *Service) MailReady() bool { return s.config().Mail.Pass != "" }

// SendHTML sends someone a web-format email from the sender mailbox, with a plain text version attached, for example the activation information of a new account.
// images are the PNG images referenced in the body as cid:name.
func (s *Service) SendHTML(ctx context.Context, to, title, html, text string, images map[string][]byte) error {
	m := s.config().Mail
	if m.Pass == "" {
		return errors.New("Set up a sender email first")
	}
	addr, err := mail.ParseAddress(to)
	if err != nil {
		return errors.New("Invalid recipient email")
	}
	from, err := m.from()
	if err != nil {
		return err
	}
	list := []*mail.Address{addr}
	return m.deliver(ctx, from, list, build(from, list, title, html, text, images, nil), timeout)
}

// from is the sender; YesNAS is shown when no name is given
func (m Mail) from() (*mail.Address, error) {
	a, err := mail.ParseAddress(m.sender())
	if err != nil {
		return nil, errors.New("Invalid sender email")
	}
	if a.Name == "" {
		a.Name = Brand
	}
	return a, nil
}

type file struct {
	name string
	data []byte
}

// attach writes an email with an attachment: the subject is the file name and the body is the note.
// lang is the language of the fixed text in the email.
func attach(from *mail.Address, to []*mail.Address, name, note string, data []byte, lang string) []byte {
	name = strings.ToValidUTF8(strings.Map(func(r rune) rune {
		if r < ' ' || r == 0x7f {
			return '_'
		}
		return r
	}, name), "_")
	p := page{Lang: lang, Title: name, Rows: [][2]string{{i18n.T(lang, "Attachment"), name}, {i18n.T(lang, "Size"), i18n.T(lang, size(len(data)))}}}
	if note = strings.TrimSpace(note); note != "" {
		p.Lines = strings.Split(note, "\n")
	} else {
		p.Lines = []string{i18n.T(lang, "Sent you a file. It's attached.")}
	}
	return build(from, to, name, p.html(), p.text(), map[string][]byte{"logo": logo}, &file{name, data})
}

// build writes the whole email. Structure: mixed (related (alternative (plain text, web), images), attachments); with no attachment the outermost is related.
func build(from *mail.Address, to []*mail.Address, subject, html, text string, images map[string][]byte, att *file) []byte {
	var b bytes.Buffer
	names := make([]string, len(to))
	for i, a := range to {
		names[i] = a.String()
	}
	stamp := fmt.Sprint(time.Now().UnixNano())
	mixed, related, alt := "yesnas-m-"+stamp, "yesnas-r-"+stamp, "yesnas-a-"+stamp
	top := "multipart/related; boundary=" + related
	if att != nil {
		top = "multipart/mixed; boundary=" + mixed
	}
	fmt.Fprintf(&b, "From: %s\r\nTo: %s\r\nSubject: %s\r\nDate: %s\r\nMIME-Version: 1.0\r\nContent-Type: %s\r\n\r\n",
		from, strings.Join(names, ",\r\n "), strings.ReplaceAll(mime.BEncoding.Encode("utf-8", subject), "?= =?", "?=\r\n =?"), time.Now().Format(time.RFC1123Z), top)
	if att != nil {
		fmt.Fprintf(&b, "--%s\r\nContent-Type: multipart/related; boundary=%s\r\n\r\n", mixed, related)
	}
	fmt.Fprintf(&b, "--%s\r\nContent-Type: multipart/alternative; boundary=%s\r\n\r\n", related, alt)
	for _, part := range [][2]string{{"text/plain", text}, {"text/html", html}} {
		fmt.Fprintf(&b, "--%s\r\nContent-Type: %s; charset=utf-8\r\nContent-Transfer-Encoding: base64\r\n\r\n", alt, part[0])
		wrap(&b, []byte(part[1]))
	}
	fmt.Fprintf(&b, "--%s--\r\n", alt)
	for _, id := range slices.Sorted(maps.Keys(images)) {
		fmt.Fprintf(&b, "--%s\r\nContent-Type: image/png\r\nContent-ID: <%s>\r\nContent-Disposition: inline; filename=\"%s.png\"\r\nContent-Transfer-Encoding: base64\r\n\r\n", related, id, id)
		wrap(&b, images[id])
	}
	fmt.Fprintf(&b, "--%s--\r\n", related)
	if att != nil {
		kind, _, _ := strings.Cut(mime.TypeByExtension(strings.ToLower(filepath.Ext(att.name))), ";")
		if kind == "" {
			kind = "application/octet-stream"
		}
		fmt.Fprintf(&b, "--%s\r\nContent-Type: %s\r\nContent-Disposition: %s\r\nContent-Transfer-Encoding: base64\r\n\r\n", mixed, kind, mime.FormatMediaType("attachment", map[string]string{"filename": att.name}))
		wrap(&b, att.data)
		fmt.Fprintf(&b, "--%s--\r\n", mixed)
	}
	return b.Bytes()
}

// wrap writes base64, 76 characters per line.
func wrap(b *bytes.Buffer, data []byte) {
	for part := range slices.Chunk(data, 57) {
		b.WriteString(base64.StdEncoding.EncodeToString(part))
		b.WriteString("\r\n")
	}
}

// size is the size for people to read
func size(n int) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.0f KB", float64(n)/(1<<10))
	}
	return fmt.Sprintf("%d bytes", n)
}

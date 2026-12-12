package notify

import (
	"bytes"
	"io"
	"mime"
	"mime/multipart"
	"net/mail"
	"strings"
	"testing"

	"encoding/base64"
)

func TestAttach(t *testing.T) {
	data := bytes.Repeat([]byte("YesNAS\x00\xff"), 5000)
	to := []*mail.Address{{Address: "a@example.com"}, {Name: "Zoë Müller", Address: "b@example.com"}}
	name := "Ünïcödé fïlé nämé thät ïs qüïté löng\r\nBcc: x@example.com rëpört.docx"
	m, err := mail.ReadMessage(bytes.NewReader(attach(&mail.Address{Address: "me@example.com"}, to, name, "Hello", data, "")))
	if err != nil {
		t.Fatal(err)
	}
	list, err := m.Header.AddressList("To")
	if err != nil || len(list) != 2 || list[1].Name != "Zoë Müller" || m.Header.Get("Bcc") != "" {
		t.Fatal(list, err)
	}
	clean := "Ünïcödé fïlé nämé thät ïs qüïté löng__Bcc: x@example.com rëpört.docx"
	if s, err := new(mime.WordDecoder).DecodeHeader(m.Header.Get("Subject")); err != nil || s != clean {
		t.Fatal(s, err)
	}
	_, p, _ := mime.ParseMediaType(m.Header.Get("Content-Type"))
	r := multipart.NewReader(m.Body, p["boundary"])
	first, err := r.NextPart()
	if err != nil || !strings.HasPrefix(first.Header.Get("Content-Type"), "multipart/related") {
		t.Fatal(first.Header, err)
	}
	if body, _ := io.ReadAll(first); !bytes.Contains(body, []byte("Content-ID: <logo>")) {
		t.Fatal("no logo")
	}
	for i, want := range [][]byte{data} {
		i++
		part, err := r.NextPart()
		if err != nil {
			t.Fatal(err)
		}
		got, err := io.ReadAll(base64.NewDecoder(base64.StdEncoding, part))
		if err != nil || !bytes.Equal(got, want) {
			t.Fatal(i, len(got), err)
		}
		if i == 1 {
			if _, q, err := mime.ParseMediaType(part.Header.Get("Content-Disposition")); err != nil || q["filename"] != clean {
				t.Fatal(q, err)
			}
		}
	}
}

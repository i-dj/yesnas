package files

import (
	"bytes"
	"cmp"
	"errors"
	"io"
	"os"
	"path/filepath"
	"syscall"
	"unicode/utf8"

	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/encoding/unicode"

	"yesnas/internal/steady"
)

const maxText = 2 << 20

// Text is the content of a text file. More means it is too large and only the beginning is included, so it cannot be saved.
type Text struct {
	Text     string `json:"text"`
	Code     string `json:"code"`     // encoding, kept as is when saving
	Modified int64  `json:"modified"` // nanoseconds are too large for the web page to store, so use microseconds
	Write    bool   `json:"write"`
	More     bool   `json:"more"`
}

var codes = map[string]encoding.Encoding{
	"utf-8":     encoding.Nop,
	"utf-8-bom": unicode.UTF8BOM,
	"utf-16le":  unicode.UTF16(unicode.LittleEndian, unicode.UseBOM),
	"utf-16be":  unicode.UTF16(unicode.BigEndian, unicode.UseBOM),
	"gb18030":   simplifiedchinese.GB18030,
}

var errBinary = errors.New("This isn't a text file")

func decode(b []byte) (text, code string, err error) {
	switch {
	case bytes.HasPrefix(b, []byte{0xef, 0xbb, 0xbf}):
		code = "utf-8-bom"
	case bytes.HasPrefix(b, []byte{0xff, 0xfe}):
		code = "utf-16le"
	case bytes.HasPrefix(b, []byte{0xfe, 0xff}):
		code = "utf-16be"
	case bytes.IndexByte(b, 0) >= 0:
		return "", "", errBinary
	case utf8.Valid(b):
		return string(b), "utf-8", nil
	default:
		code = "gb18030" // Windows Chinese files from before
	}
	out, err := codes[code].NewDecoder().Bytes(b)
	if err != nil || bytes.ContainsRune(out, utf8.RuneError) {
		return "", "", errBinary
	}
	return string(out), code, nil
}

func readText(path string) (Text, error) {
	st, err := os.Stat(path)
	if err != nil {
		return Text{}, plain(err)
	}
	if !st.Mode().IsRegular() {
		return Text{}, errBinary
	}
	f, err := steady.Open(path)
	if err != nil {
		return Text{}, plain(err)
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, maxText+1))
	if err != nil {
		return Text{}, plain(err)
	}
	t := Text{Modified: st.ModTime().UnixMicro(), More: len(b) > maxText}
	if t.More { // cut at a whole line, so a character is never split
		b = b[:maxText]
		if i := bytes.LastIndexByte(b, '\n'); i > 0 {
			b = b[:i+1]
		} else {
			for i := 0; i < 3 && len(b) > 0 && !utf8.Valid(b); i++ {
				b = b[:len(b)-1]
			}
		}
	}
	if t.Text, t.Code, err = decode(b); err != nil {
		return Text{}, err
	}
	t.Write = !t.More && writable(path)
	return t, nil
}

var errChanged = errors.New("The file was changed by another app")

// saveText saves text. It returns errChanged if another program changed the file after it was opened; a modified of 0 means overwrite anyway.
func saveText(path, text, code string, modified int64) (int64, error) {
	// the file the link points to is the one to change
	path, err := filepath.EvalSymlinks(path)
	if err != nil {
		return 0, plain(err)
	}
	st, err := os.Stat(path)
	if err != nil {
		return 0, plain(err)
	}
	if !st.Mode().IsRegular() {
		return 0, errBinary
	}
	if st.Size() > 2*maxText {
		return 0, errors.New("The file is too large to edit here")
	}
	if modified != 0 && st.ModTime().UnixMicro() != modified {
		return 0, errChanged
	}
	if !writable(path) {
		return 0, errors.New("You don't have permission to edit this file")
	}
	enc, ok := codes[code]
	if !ok {
		return 0, errors.New("This encoding isn't supported")
	}
	b, err := enc.NewEncoder().Bytes([]byte(text))
	if err != nil {
		return 0, errors.New("Some characters can't be saved in the file's original encoding")
	}
	if err := overwrite(path, b, st.Size()); err != nil {
		return 0, plain(err)
	}
	if st, err = os.Stat(path); err != nil {
		return 0, plain(err)
	}
	return st.ModTime().UnixMicro(), nil
}

// overwrite writes directly to the original file: owner, permissions and hard links stay the same, so a config file mounted on its own into a container is updated too. If the write cannot finish, the original content is put back.
func overwrite(path string, b []byte, size int64) error {
	if int64(len(b)) > size && uint64(int64(len(b))-size) > free(filepath.Dir(path)) {
		return syscall.ENOSPC
	}
	old, err := steady.ReadFile(path)
	if err != nil {
		return err
	}
	f, err := steady.OpenFile(path, os.O_WRONLY, 0)
	if err != nil {
		return err
	}
	defer f.Close()
	put := func(b []byte) error {
		_, err := f.WriteAt(b, 0)
		return cmp.Or(err, f.Truncate(int64(len(b))), f.Sync())
	}
	if err := put(b); err != nil {
		_ = put(old)
		return err
	}
	return nil
}

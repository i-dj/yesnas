package containers

import (
	"bufio"
	"context"
	"encoding/binary"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

const (
	logTail    = "500"
	maxLogLine = 8 << 10 // overlong lines are truncated for display
)

var ansi = regexp.MustCompile(`\x1b\[[0-9;?]*[A-Za-z]`)

type LogLine struct {
	T int64  `json:"t"` // Unix milliseconds
	S string `json:"s"`
}

// Logs first gives the recent log, then keeps following until the container stops or ctx ends.
func (d *Docker) Logs(ctx context.Context, id string, each func(LogLine)) error {
	var info struct{ Config struct{ Tty bool } }
	if err := d.get(ctx, "/containers/"+id+"/json", nil, &info); err != nil {
		return err
	}
	body, err := d.do(ctx, http.MethodGet, "/containers/"+id+"/logs", url.Values{
		"follow": {"1"}, "stdout": {"1"}, "stderr": {"1"}, "timestamps": {"1"}, "tail": {logTail}})
	if err != nil {
		return err
	}
	defer body.Close()
	var r io.Reader = body
	if !info.Config.Tty {
		r = &demux{r: bufio.NewReader(body)}
	}
	sc := bufio.NewScanner(r)
	sc.Buffer(nil, 1<<20)
	for sc.Scan() {
		each(parseLine(sc.Text()))
	}
	return sc.Err()
}

func parseLine(s string) LogLine {
	stamp, text, _ := strings.Cut(s, " ")
	t, err := time.Parse(time.RFC3339Nano, stamp)
	if err != nil {
		t, text = time.Now(), s
	}
	if len(text) > maxLogLine {
		text = text[:maxLogLine] + "…"
	}
	text = strings.TrimRight(ansi.ReplaceAllString(text, ""), "\r")
	return LogLine{t.UnixMilli(), strings.ToValidUTF8(text, "�")}
}

// demux removes the 8-byte header Docker adds before each chunk of output (stdout and stderr share one connection).
type demux struct {
	r    io.Reader
	left uint32
}

func (d *demux) Read(p []byte) (int, error) {
	for d.left == 0 {
		var head [8]byte
		if _, err := io.ReadFull(d.r, head[:]); err != nil {
			return 0, err
		}
		d.left = binary.BigEndian.Uint32(head[4:])
	}
	n, err := d.r.Read(p[:min(len(p), int(d.left))])
	d.left -= uint32(n)
	return n, err
}

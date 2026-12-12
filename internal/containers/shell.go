package containers

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"yesnas/internal/terminal"
)

// use bash if there is one; exit code 126 or 127 means the container doesn't even have sh.
var shellCmd = []string{"/bin/sh", "-c", "command -v bash >/dev/null 2>&1 && exec bash; exec sh"}

type execution struct {
	net.Conn
	r  *bufio.Reader
	d  *Docker
	id string
}

// Shell enters a container, equivalent to docker exec -it.
func (s *Service) Shell(ctx context.Context, id string) (terminal.Session, string, error) {
	c, err := s.find(id)
	if err != nil {
		return nil, "", err
	}
	if !c.Running() {
		return nil, c.Name, errors.New("The container isn't running")
	}
	res, err := s.docker.send(ctx, http.MethodPost, "/containers/"+c.ID+"/exec", nil, nil, object{
		"AttachStdin": true, "AttachStdout": true, "AttachStderr": true, "Tty": true, "Cmd": shellCmd, "Env": []string{"TERM=xterm-256color", "LANG=C.UTF-8"}})
	if err != nil {
		return nil, c.Name, err
	}
	defer res.Close()
	var ex struct{ ID string }
	if err := json.NewDecoder(res).Decode(&ex); err != nil {
		return nil, c.Name, err
	}
	// this endpoint turns the connection into a two-way data channel, so connect separately
	conn, err := s.docker.dial(ctx)
	if err != nil {
		return nil, c.Name, err
	}
	body := `{"Detach":false,"Tty":true}`
	_ = conn.SetDeadline(time.Now().Add(15 * time.Second))
	fmt.Fprintf(conn, "POST /exec/%s/start HTTP/1.1\r\nHost: docker\r\nContent-Type: application/json\r\nConnection: Upgrade\r\nUpgrade: tcp\r\nContent-Length: %d\r\n\r\n%s", ex.ID, len(body), body)
	r := bufio.NewReader(conn)
	head, err := http.ReadResponse(r, nil)
	if err != nil {
		conn.Close()
		return nil, c.Name, err
	}
	if head.StatusCode != http.StatusSwitchingProtocols && head.StatusCode != http.StatusOK {
		var msg struct{ Message string }
		_ = json.NewDecoder(head.Body).Decode(&msg)
		conn.Close()
		if strings.Contains(msg.Message, "no such file") {
			msg.Message = "This container has no shell"
		}
		return nil, c.Name, errors.New(msg.Message)
	}
	_ = conn.SetDeadline(time.Time{})
	return &execution{conn, r, s.docker, ex.ID}, c.Name, nil
}

func (e *execution) Read(p []byte) (int, error) { return e.r.Read(p) }
func (e *execution) State() (string, bool)      { return "", false }

func (e *execution) Resize(cols, rows uint16) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return e.d.call(ctx, http.MethodPost, "/exec/"+e.id+"/resize", url.Values{"w": {fmt.Sprint(cols)}, "h": {fmt.Sprint(rows)}}, nil)
}

// Close lets the shell exit first; if simply disconnected it would stay in the container forever.
func (e *execution) Close() error {
	_ = e.SetWriteDeadline(time.Now().Add(time.Second))
	_, _ = e.Write([]byte("\x03\x04"))
	time.Sleep(100 * time.Millisecond)
	return e.Conn.Close()
}

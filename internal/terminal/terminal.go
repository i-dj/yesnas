// Package terminal is the web terminal: the local shell, or one inside a container.
//
// The connection uses WebSocket: binary messages are the terminal's input and output, text messages are JSON control messages
// (the web page sends the window size, the server sends the current directory).
package terminal

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/coder/websocket"
	"github.com/creack/pty"
	"golang.org/x/sys/unix"

	"yesnas/internal/events"
	"yesnas/internal/httpx"
	"yesnas/internal/i18n"
)

const maxSessions = 32

// Session is a running terminal.
type Session interface {
	io.ReadWriteCloser
	Resize(cols, rows uint16) error
	// State is the current directory (empty when unknown), and whether a program is occupying the terminal.
	State() (cwd string, busy bool)
}

// Containers opens a terminal inside a container.
type Containers interface {
	Shell(ctx context.Context, id string) (Session, string, error)
}

type Recorder interface {
	Record(level events.Level, source, msg string)
}

type Service struct {
	cts  Containers
	rec  Recorder
	open atomic.Int32

	prefs Prefs
	pins  sync.Mutex
}

func New(c Containers, r Recorder, p Prefs) *Service { return &Service{cts: c, rec: r, prefs: p} }

func (s *Service) Run(context.Context) error { return nil }

func (s *Service) Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/terminal", func(w http.ResponseWriter, _ *http.Request) {
		u, _ := user.Current()
		host, _ := os.Hostname()
		httpx.JSON(w, map[string]string{"user": u.Username, "host": host, "home": u.HomeDir})
	})
	mux.HandleFunc("GET /api/v1/terminal/history", func(w http.ResponseWriter, _ *http.Request) { httpx.JSON(w, history()) })
	s.pinRoutes(mux)
	mux.HandleFunc("GET /api/v1/terminal/shell", func(w http.ResponseWriter, r *http.Request) {
		s.serve(w, r, func(context.Context) (Session, string, error) {
			sh, err := local(r.URL.Query().Get("cwd"))
			return sh, "Opened the system terminal", err
		})
	})
	mux.HandleFunc("GET /api/v1/terminal/containers/{id}", func(w http.ResponseWriter, r *http.Request) {
		s.serve(w, r, func(ctx context.Context) (Session, string, error) {
			sh, name, err := s.cts.Shell(ctx, r.PathValue("id"))
			return sh, "Opened the terminal of container " + name, err
		})
	})
}

func (s *Service) serve(w http.ResponseWriter, r *http.Request, open func(context.Context) (Session, string, error)) {
	// Accept rejects connections initiated by other websites
	ws, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	defer ws.CloseNow()
	ws.SetReadLimit(1 << 20)
	if s.open.Add(1) > maxSessions {
		s.open.Add(-1)
		_ = ws.Close(websocket.StatusTryAgainLater, i18n.R(r, "Too many terminals are open"))
		return
	}
	defer s.open.Add(-1)
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	sh, what, err := open(ctx)
	if err != nil {
		slog.Warn("terminal", "err", err)
		_ = ws.Write(ctx, websocket.MessageBinary, []byte("\x1b[31m"+i18n.R(r, err.Error())+"\x1b[0m\r\n"))
		_ = ws.Close(websocket.StatusInternalError, "")
		return
	}
	defer sh.Close()
	s.rec.Record(events.Info, "Terminal", what)

	go func() {
		defer cancel()
		buf := make([]byte, 32<<10)
		for {
			n, err := sh.Read(buf)
			if n > 0 && ws.Write(ctx, websocket.MessageBinary, buf[:n]) != nil {
				return
			}
			if err != nil {
				_ = ws.Close(websocket.StatusNormalClosure, "")
				return
			}
		}
	}()
	go func() {
		defer cancel()
		last, tick := state{Busy: true}, time.NewTicker(300*time.Millisecond)
		defer tick.Stop()
		for i := 1; ; i++ {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
			}
			var now state
			if now.Cwd, now.Busy = sh.State(); now != last {
				last = now
				b, _ := json.Marshal(now)
				if ws.Write(ctx, websocket.MessageText, b) != nil {
					return
				}
			}
			if i%100 == 0 { // notice a disconnected web page promptly
				ping, done := context.WithTimeout(ctx, 10*time.Second)
				err := ws.Ping(ping)
				done()
				if err != nil {
					return
				}
			}
		}
	}()
	for {
		kind, b, err := ws.Read(ctx)
		if err != nil {
			return
		}
		if kind == websocket.MessageBinary {
			if _, err := sh.Write(b); err != nil {
				return
			}
			continue
		}
		var size struct{ Cols, Rows uint16 }
		if json.Unmarshal(b, &size) == nil && size.Cols > 0 && size.Rows > 0 {
			_ = sh.Resize(size.Cols, size.Rows)
		}
	}
}

type state struct {
	Cwd  string `json:"cwd"`
	Busy bool   `json:"busy"`
}

type shell struct {
	*os.File
	cmd *exec.Cmd
}

// local opens a login shell as the user running this program, same as an SSH login.
func local(dir string) (Session, error) {
	u, err := user.Current()
	if err != nil {
		return nil, err
	}
	bin := "/bin/bash"
	if _, err := os.Stat(bin); err != nil {
		bin = "/bin/sh"
	}
	cmd := exec.Command(bin, "-l")
	// do not pass on this program's environment variables; they hold the database password
	cmd.Env = []string{"TERM=xterm-256color", "COLORTERM=truecolor", "LANG=C.UTF-8", "HOME=" + u.HomeDir, "USER=" + u.Username, "LOGNAME=" + u.Username, "SHELL=" + bin,
		"PROMPT_COMMAND=history -a", // write each command to the history immediately, so the web page's history list can see it
		"PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin", fmt.Sprintf("XDG_RUNTIME_DIR=/run/user/%s", u.Uid)}
	cmd.Dir = u.HomeDir
	if st, err := os.Stat(dir); dir != "" && err == nil && st.IsDir() {
		// when network storage does not respond, starting a program directly in it would hang the whole web page; let env go in by itself
		cmd.Args = append([]string{"env", "-C", dir}, cmd.Args...)
		cmd.Path, cmd.Args[3] = "/usr/bin/env", bin
	}
	f, err := pty.Start(cmd)
	if err != nil {
		return nil, errors.New("Couldn't open the terminal: " + err.Error())
	}
	return &shell{f, cmd}, nil
}

func (s *shell) Resize(cols, rows uint16) error {
	return pty.Setsize(s.File, &pty.Winsize{Cols: cols, Rows: rows})
}

func (s *shell) State() (string, bool) {
	pid := s.cmd.Process.Pid
	d, _ := os.Readlink(fmt.Sprintf("/proc/%d/cwd", pid))
	group := 0
	if c, err := s.File.SyscallConn(); err == nil {
		_ = c.Control(func(fd uintptr) { group, _ = unix.IoctlGetInt(int(fd), unix.TIOCGPGRP) })
	}
	return d, group != pid // the foreground is not the shell itself
}

// history is the most recently used commands, newest first, without duplicates.
func history() []string {
	out := []string{}
	home, _ := os.UserHomeDir()
	b, err := os.ReadFile(filepath.Join(home, ".bash_history"))
	if err != nil {
		return out
	}
	lines, seen := strings.Split(string(b), "\n"), map[string]bool{}
	for i := len(lines) - 1; i >= 0 && len(out) < 200; i-- {
		l := strings.TrimSpace(lines[i])
		if l == "" || l[0] == '#' || seen[l] {
			continue
		}
		seen[l] = true
		out = append(out, l)
	}
	return out
}

// Close notifies the program inside to exit, like closing a terminal window.
func (s *shell) Close() error {
	_ = syscall.Kill(-s.cmd.Process.Pid, syscall.SIGHUP)
	err := s.File.Close()
	go func() {
		t := time.AfterFunc(5*time.Second, func() { _ = s.cmd.Process.Kill() })
		defer t.Stop()
		_ = s.cmd.Wait()
	}()
	return err
}

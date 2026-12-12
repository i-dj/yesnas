package events

import (
	"bufio"
	"context"
	"fmt"
	"log/slog"
	"os/exec"
	"regexp"
	"sync"
	"time"
)

// Within quietFor, repeated logins by the same user from the same address are recorded once: scripts connect frequently. Failed logins are merged over this time as well.
const quietFor = 10 * time.Minute

var (
	accepted = regexp.MustCompile(`^Accepted \S+ for (\S+) from (\S+) port`)
	// the user name is filled in by the other side and may contain spaces, so the address is taken from the last occurrence
	denied = regexp.MustCompile(`^Failed \S+ for (?:invalid user )?(.*) from (\S+) port (\d+)`)
	// no usable key, or gave up while entering the password
	gaveUp = regexp.MustCompile(`^(?:Connection (?:closed|reset) by|Disconnected from) (?:authenticating|invalid) user (.*) (\S+) port (\d+) \[preauth\]`)
)

// logins turns the SSH log into events.
type logins struct {
	record func(Level, string, string)
	mu     sync.Mutex
	seen   map[string]time.Time
	failed map[string]*failures // by address
}

type failures struct {
	port string // the most recent failed connection
	more int    // number of failures after the first one was recorded
}

func newLogins(record func(Level, string, string)) *logins {
	return &logins{record: record, seen: map[string]time.Time{}, failed: map[string]*failures{}}
}

func (l *logins) line(s string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if m := accepted.FindStringSubmatch(s); m != nil {
		key, now := m[1]+"@"+m[2], time.Now()
		if now.Sub(l.seen[key]) > quietFor {
			done := Acting(m[1]) // the user name of a successful login is real; record it as the actor
			l.record(Info, "Accounts", m[1]+" signed in to SSH from "+m[2])
			done()
		}
		l.seen[key] = now
		return
	}
	m := denied.FindStringSubmatch(s)
	quit := m == nil
	if quit {
		m = gaveUp.FindStringSubmatch(s)
	}
	if m == nil {
		return
	}
	user, ip, port := []rune(m[1]), m[2], m[3]
	if f := l.failed[ip]; f != nil {
		if !quit || f.port != port { // disconnected after a wrong password; do not count it again
			f.more++
		}
		f.port = port
		return
	}
	l.failed[ip] = &failures{port: port}
	l.record(Warn, "Accounts", fmt.Sprintf("SSH sign-in failed from %s, username %s", ip, string(user[:min(len(user), 32)])))
	time.AfterFunc(quietFor, func() { l.flush(ip) })
}

// flush reports the failures that came later in this period as one.
func (l *logins) flush(ip string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if f := l.failed[ip]; f != nil && f.more > 0 {
		l.record(Warn, "Accounts", fmt.Sprintf("SSH sign-in failed from %s, %d more times in 10 minutes", ip, f.more))
	}
	delete(l.failed, ip)
}

// watchLogins follows the system log and records SSH logins; if the log cannot be read, it retries periodically.
func watchLogins(ctx context.Context, record func(Level, string, string)) {
	l := newLogins(record)
	for ctx.Err() == nil {
		err := follow(ctx, l.line)
		if ctx.Err() == nil {
			slog.Warn("follow journal", "err", err)
		}
		select {
		case <-ctx.Done():
		case <-time.After(time.Minute):
		}
	}
}

func follow(ctx context.Context, each func(line string)) error {
	// In newer OpenSSH the session process is called sshd-session, and the one before login is called sshd-auth
	cmd := exec.CommandContext(ctx, "journalctl", "--follow", "--lines=0", "--output=cat", "--identifier=sshd", "--identifier=sshd-session", "--identifier=sshd-auth")
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	for sc := bufio.NewScanner(out); sc.Scan(); {
		each(sc.Text())
	}
	return cmd.Wait()
}

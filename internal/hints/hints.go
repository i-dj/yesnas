// Package hints adds a cause and how to handle it to problem logs: first recognize by rules, and ask an AI if not recognized.
package hints

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"time"

	"yesnas/internal/events"
)

const (
	keep    = 6 * time.Hour // the same problem is not analyzed again within this time
	perDay  = 30            // at most this many AI queries per day
	maxKeys = 500
)

type Service struct {
	// Why is the reason a container cannot start, found in its log
	Why func(ctx context.Context, name string) string
	// Ask asks an AI; returns empty if no AI is connected
	Ask func(ctx context.Context, e events.Event) string

	mu    sync.Mutex
	known map[string]known
	asked []time.Time
}

type known struct {
	hint string
	at   time.Time
}

var digits = regexp.MustCompile(`\d+`)

// Explain is the cause and how to handle a log entry; empty if it is not a problem or is not recognized.
func (s *Service) Explain(ctx context.Context, e events.Event) string {
	if e.Level != events.Warn && e.Level != events.Error || mine(e.Message) {
		return ""
	}
	key := e.Source + "|" + digits.ReplaceAllString(e.Message, "#")
	s.mu.Lock()
	if s.known == nil {
		s.known = map[string]known{}
	}
	if k, ok := s.known[key]; ok && time.Since(k.at) < keep {
		s.mu.Unlock()
		return k.hint
	}
	s.mu.Unlock()

	hint := s.rules(ctx, e)
	if hint == "" && failed(e.Message) && s.Ask != nil && s.allow() {
		hint = s.Ask(ctx, e)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.known) >= maxKeys {
		clear(s.known)
	}
	s.known[key] = known{hint, time.Now()}
	return hint
}

func (s *Service) allow() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	day := time.Now().Add(-24 * time.Hour)
	for len(s.asked) > 0 && s.asked[0].Before(day) {
		s.asked = s.asked[1:]
	}
	if len(s.asked) >= perDay {
		return false
	}
	s.asked = append(s.asked, time.Now())
	return true
}

// mine is an operation the owner did; recording it as a warning is only a reminder, and it needs no analysis.
func mine(msg string) bool {
	for _, p := range []string{"Delete", "Permanently delete", "Signed out of Tailscale"} {
		if strings.HasPrefix(msg, p) {
			return true
		}
	}
	return strings.Contains(msg, "turned off two-factor authentication") || strings.Contains(msg, ": removed drive ") || strings.Contains(msg, ": rolled back to snapshot")
}

var failure = regexp.MustCompile(`(?i)fail|error|couldn't|can't|cannot|unable|unexpected|didn't|wasn't|isn't|timed out|time ?out|not enough|running out|damaged|corrupt|missing|needs you to sign in|needs attention`)

func failed(msg string) bool { return failure.MatchString(msg) }

type rule struct {
	source string // empty means no limit
	match  *regexp.Regexp
	hint   func(m []string) string
}

func fixed(s string) func([]string) string { return func([]string) string { return s } }

var (
	exited  = regexp.MustCompile(`^(.+) exited unexpectedly \(code (\d+)\)$`)
	healthy = regexp.MustCompile(`^(.+) failed its health check$`)
	private = regexp.MustCompile(`^(10\.|127\.|192\.168\.|172\.(1[6-9]|2\d|3[01])\.|fe80:|fd|::1)`)
)

// who says where the failed login came from
func who(ip string) string {
	if private.MatchString(ip) {
		return "It came from the local network. Most likely you or one of your devices used the wrong password; an old device with a saved old password can cause this too."
	}
	return "It came from the internet. Someone may be guessing passwords. Make sure the password is long and turn on two-factor authentication; if you don't need remote access, turn off port mapping."
}

var rules = []rule{
	{"Storage", regexp.MustCompile(`has a failed or missing drive`), fixed("The storage pool is missing a drive or a drive has failed. Your data is still there, but there's no redundancy left; if another drive fails, data will be lost. Find the drive in Storage pools, replace it, then click Repair.")},
	{"Storage", regexp.MustCompile(`is about to fail`), fixed("This drive's self-test reported serious problems and it could fail at any time. Back up important data now, then replace the drive.")},
	{"Storage", regexp.MustCompile(`needs attention: (.+)`), func(m []string) string {
		return fmt.Sprintf("The drive shows early signs of trouble (%s) but still works for now. Check again in a few days; if the numbers grow, plan to replace it.", m[1])
	}},
	{"Storage", regexp.MustCompile(`is running out of space`), fixed("Go to Storage pools → Space analysis to find things to clean up. Snapshots and Trash take space too; if space stays short, add a drive.")},
	{"Remote access", regexp.MustCompile(`The Tailscale tunnel needs you to sign in to Tailscale`), fixed("Your Tailscale sign-in has expired, so the tunnel can't be reached from outside for now. Sign in again in Settings → Remote access → Tailscale tunnel.")},
	{"Remote access", regexp.MustCompile(`^Couldn't get a certificate`), fixed("To get a certificate, the domain must point to this NAS and be reachable from the internet. Make sure DDNS works and port mapping is on in your router, then try again.")},
	{"Remote access", regexp.MustCompile(`^Couldn't update DDNS`), fixed("The domain wasn't updated this time; if your public IP changed, you won't be able to connect from outside. Check that the NAS is online and the DDNS token is valid. It will retry automatically.")},
	{"Virtual machines", regexp.MustCompile(`didn't respond to shutdown`), fixed("The VM's system ignored the shutdown request. It may be busy or lack shutdown support, so your changes haven't taken effect. Shut it down from the console, or force it off and start it again.")},
	{"Accounts", regexp.MustCompile(`entered too many incorrect verification codes`), fixed("Someone entered the correct password but not the verification code. Your password may have leaked. Change it now.")},
	{"Accounts", regexp.MustCompile(`used a recovery code`), fixed("Recovery codes work only once, and two-factor authentication is now off. If this was you, turn two-factor authentication back on.")},
	{"Accounts", regexp.MustCompile(`^(?:(\S+) entered wrong (?:WebDAV )?passwords|SSH sign-in failed from (\S+?),)`), func(m []string) string {
		return who(m[1] + m[2])
	}},
	{"Containers", regexp.MustCompile(`was moved, but the original`), fixed("The new location is working and the old folder is still there. Once you've confirmed the app works, you can delete the old folder to free up space.")},
	{"Containers", regexp.MustCompile(`restarted while moving`), fixed("The move was interrupted. The original data is untouched and the app is still in its old location. Just move it again.")},
}

// common is the usual causes among various errors; earlier ones take priority
var common = []rule{
	{"", regexp.MustCompile(`(?i)no space left|out of space|disk (is )?full`), fixed("Storage is full. Use Space analysis to clean up unused files, snapshots and Trash, or pick a location with free space.")},
	{"", regexp.MustCompile(`(?i)quota|insufficient.?storage|cloud drive.*full`), fixed("The cloud drive is full. Delete old files there or upgrade its storage, and things will continue as usual.")},
	{"", regexp.MustCompile(`(?i)invalid_grant|token.*(expired|invalid|revoked)|unauthorized|\b401\b|sign in again`), fixed("The account authorization has expired. Sign in again in the settings for that cloud drive or service.")},
	{"", regexp.MustCompile(`(?i)permission denied|operation not permitted|EACCES|no permission`), fixed("No permission to read or write that folder. For an app, click \"Fix permissions\" on the container page; for sharing or backup, check the folder's owner and permissions.")},
	{"", regexp.MustCompile(`(?i)address already in use|port is already allocated|port .*in use`), fixed("The port is used by another program. Choose a different port, or stop the program using it first.")},
	{"", regexp.MustCompile(`(?i)no such host|could not resolve|server misbehaving|resolve`), fixed("The domain couldn't be resolved, most likely because the NAS is offline or DNS isn't working. Check the network settings; it will retry automatically once things recover.")},
	{"", regexp.MustCompile(`(?i)i/o timeout|deadline exceeded|timed? ?out`), fixed("The network timed out because the other side is slow or the connection is unstable. It usually retries automatically; if this keeps happening, check the network.")},
	{"", regexp.MustCompile(`(?i)connection refused|connection reset|network is unreachable|couldn't reach`), fixed("Couldn't connect. Check that the other device or service is on, the address is right, and the NAS is online.")},
	{"", regexp.MustCompile(`(?i)x509|certificate|tls:`), fixed("There's a problem with the other side's certificate. It may have expired, or the system time may be wrong. Check that the NAS's time is correct.")},
	{"", regexp.MustCompile(`(?i)no such file|not found|doesn't exist|couldn't find`), fixed("A needed file or folder is missing. It may have been moved or renamed, or the storage isn't mounted. Make sure it's still where it was.")},
	{"", regexp.MustCompile(`(?i)out of memory|cannot allocate memory|not enough memory`), fixed("Out of memory. Close apps or VMs you don't need right now, or give it less memory.")},
}

func (s *Service) rules(ctx context.Context, e events.Event) string {
	// container exited abnormally: look at its own log
	if e.Source == "Containers" {
		if m := exited.FindStringSubmatch(e.Message); m != nil {
			if m[2] == "139" {
				return "The program crashed on its own, most likely due to a problem with this image version. Try a different version."
			}
			return s.container(ctx, m[1])
		}
		if m := healthy.FindStringSubmatch(e.Message); m != nil {
			return s.container(ctx, m[1])
		}
	}
	for _, list := range [][]rule{rules, common} {
		for _, r := range list {
			if r.source != "" && r.source != e.Source {
				continue
			}
			if m := r.match.FindStringSubmatch(e.Message); m != nil {
				return r.hint(m)
			}
		}
	}
	return ""
}

func (s *Service) container(ctx context.Context, name string) string {
	if s.Why == nil {
		return ""
	}
	why := s.Why(ctx, name)
	if why == "" || strings.HasPrefix(why, "The program exited on its own after starting") {
		return "" // not recognized; leave it to the AI
	}
	return why + "."
}

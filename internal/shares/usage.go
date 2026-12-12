package shares

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"os/exec"
	"regexp"
	"strings"
)

// Usage is the current SMB connections and traffic; counting starts when a connection is made and is lost when it disconnects.
type Usage struct {
	Conns   []Conn    `json:"conns"`
	Traffic []Traffic `json:"traffic"`
}

type Conn struct {
	Share string `json:"share"`
	User  string `json:"user"`
	IP    string `json:"ip"`
}

type Traffic struct {
	Key   string `json:"key"` // different for each connection
	Share string `json:"share"`
	Up    uint64 `json:"up"`
	Down  uint64 `json:"down"`
}

// usage returns an error when it cannot query; it must not be treated as nobody there, or later traffic will be counted wrong.
func (m *Manager) usage(ctx context.Context) (*Usage, error) {
	who, err := exec.CommandContext(ctx, "smbstatus", "--json").Output()
	if err != nil {
		return nil, errors.New("Couldn't get SMB connections")
	}
	count, err := exec.CommandContext(ctx, "smbstatus", "-P", "--json").Output()
	if err != nil {
		return nil, errors.New("Couldn't get SMB traffic")
	}
	names := map[string]string{}
	for _, u := range m.spec.Users {
		names[u.account()] = u.Name
	}
	return parseUsage(who, count, names)
}

// profileKey looks like Photos:1234.0[192.168.1.5]
var profileKey = regexp.MustCompile(`^(.+):\d+\.\d+\[.*\]$`)

func parseUsage(who, count []byte, names map[string]string) (*Usage, error) {
	var a struct {
		Sessions map[string]struct {
			Username string
		}
		Tcons map[string]struct {
			Service   string
			SessionID string `json:"session_id"`
			Machine   string
		}
	}
	type call struct{ Inbytes, Outbytes uint64 }
	var b struct {
		Profile map[string]struct {
			Calls struct {
				Read  call `json:"smb2_read"`
				Write call `json:"smb2_write"`
			} `json:"SMB2 Calls"`
		} `json:"Extended Profile"`
	}
	if err := errors.Join(json.Unmarshal(who, &a), json.Unmarshal(count, &b)); err != nil {
		return nil, err
	}
	out := &Usage{Conns: []Conn{}, Traffic: []Traffic{}}
	for _, t := range a.Tcons {
		if strings.EqualFold(t.Service, "IPC$") {
			continue
		}
		user := a.Sessions[t.SessionID].Username
		if n := names[user]; n != "" {
			user = n
		}
		out.Conns = append(out.Conns, Conn{t.Service, user, t.Machine})
	}
	for k, p := range b.Profile {
		if f := profileKey.FindStringSubmatch(k); f != nil {
			out.Traffic = append(out.Traffic, Traffic{k, f[1], p.Calls.Write.Inbytes, p.Calls.Read.Outbytes})
		}
	}
	return out, nil
}

// count makes the running smbd start counting: the smbd profiling level is only read at startup. Connections already open must reconnect to be counted.
func count(ctx context.Context) {
	if out, err := exec.CommandContext(ctx, "smbcontrol", "smbd", "profile", "count").CombinedOutput(); err != nil {
		slog.Warn("smbd profile", "err", err, "out", string(out))
	}
}

package storage

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/user"
	"path/filepath"
	"slices"
	"time"

	"yesnas/internal/events"
	"yesnas/internal/httpx"
	"yesnas/internal/i18n"
)

// HelperSocket is the address of the root component yesnas-helper.
//
// Test instances use YESNAS_HELPER to switch to another address, so the real system is not touched.
var HelperSocket = cmp.Or(os.Getenv("YESNAS_HELPER"), "/run/yesnas/helper.sock")

var actions = []string{"mount", "unmount", "eject", "rename", "create", "format", "delete", "expand", "replace", "spare", "unspare", "scrub", "bench", "key", "test", "wipe", "system", "locate"}

func dialHelper(ctx context.Context, _, _ string) (net.Conn, error) {
	return new(net.Dialer).DialContext(ctx, "unix", HelperSocket)
}

var helper = &http.Client{Transport: &http.Transport{DialContext: dialHelper, DisableKeepAlives: true}}

// HelperVersion is incremented when the interface changes; a different version requires reinstalling, so an old component does not misread new requests.
const HelperVersion = "19"

// HelperReady means the root component is running and the version is correct.
func HelperReady(ctx context.Context) bool { return HelperText(ctx, "version") == HelperVersion }

// LanAddr is the address on the default network. The web page may be reached through a proxy or domain name, so the one in the URL cannot be used. The UDP connection does not actually send data.
func LanAddr() string {
	c, err := net.Dial("udp4", "192.0.2.1:9")
	if err != nil {
		return ""
	}
	defer c.Close()
	return c.LocalAddr().(*net.UDPAddr).IP.String()
}

// SetupCommand is the command to install the root component, runnable on your own computer; the program is in bin/ and the script is next to it in deploy/.
func SetupCommand() string {
	exe, _ := os.Executable()
	cmd := "sudo sh " + filepath.Join(filepath.Dir(exe), "../deploy/helper.sh")
	me, err := user.Current()
	if addr := LanAddr(); err == nil && addr != "" {
		return fmt.Sprintf(`ssh -t %s@%s "%s"`, me.Username, addr, cmd)
	}
	return cmd
}

// manage forwards storage operations to the root component, which checks and executes them; afterwards it returns the latest drives and storage pools.
func (s *Service) manage(w http.ResponseWriter, r *http.Request) {
	action := r.PathValue("action")
	if !slices.Contains(actions, action) {
		httpx.Fail(w, http.StatusNotFound, "Unknown action")
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 64<<10))
	if err != nil {
		httpx.Fail(w, http.StatusBadRequest, "Invalid request")
		return
	}
	ctx := context.WithoutCancel(r.Context())
	if !HelperReady(ctx) {
		httpx.Fail(w, http.StatusServiceUnavailable, "The storage helper isn't running or needs an update: "+SetupCommand())
		return
	}
	var req request
	_ = json.Unmarshal(body, &req)
	if err := s.blocked(req); err != nil {
		httpx.Fail(w, http.StatusConflict, err.Error())
		return
	}
	what := s.what(action, req)
	// first see who is using it and say which VM or container, so the user does not just see the component's English error
	if err := s.inUse(ctx, action, req); err != nil {
		s.rec.Record(events.Warn, "Storage", fmt.Sprintf("%s failed: %s", what, err))
		httpx.Fail(w, http.StatusConflict, err.Error())
		return
	}
	gone := ""
	if l := s.Layout(); l != nil && (action == "format" || action == "delete") {
		if i := slices.IndexFunc(l.Pools, func(p Pool) bool { return p.ID == req.Pool }); i >= 0 {
			gone = l.Pools[i].Mount
		}
	}
	// a drive whose pool YesNAS deletes turns empty: not announced as a newly plugged-in empty drive
	changed := s.changing(action, req)
	s.hush(changed, time.Now().Add(24*time.Hour))
	end := s.begin(action, req)
	out, err := CallHelper(ctx, action, body)
	if action == "locate" && err != nil && err.Error() == "Unknown action" {
		// the helper is older than this button; the version number did not change for it
		err = errors.New("Update the storage helper to use Locate: " + SetupCommand())
	}
	err = friendly(err, s.target(req))
	end(err)
	if out.Key == "" {
		s.hush(changed, time.Now().Add(quietAfter))
	}
	if err != nil {
		s.poke()
		s.rec.Record(events.Error, "Storage", fmt.Sprintf("%s failed: %s", what, err))
		httpx.Fail(w, http.StatusConflict, err.Error())
		return
	}
	if action == "locate" {
		// only a light blinks: nothing to log, and the drives didn't change
		httpx.JSON(w, map[string]string{})
		return
	}
	s.rec.Record(events.OK, "Storage", out.Message)
	if gone != "" && s.Wiped != nil {
		s.Wiped(gone)
	}
	s.poke()
	if out.Key != "" {
		httpx.JSON(w, map[string]string{"key": out.Key})
		return
	}
	l, err := readLayout(ctx)
	if err != nil {
		httpx.Fail(w, http.StatusInternalServerError, "Done, but couldn't read the drives. Refresh the page.")
		return
	}
	httpx.JSON(w, LayoutIn(i18n.Lang(r), s.withJobs(l)))
}

// quietAfter is how long after YesNAS changed a drive its pools may still come and go without a notice.
const quietAfter = 30 * time.Second

// changing lists the drives whose pools an operation makes disappear or appear.
// Eject is one too: the drive powers off and drops out, which is not someone pulling it out without ejecting.
func (s *Service) changing(action string, r request) []string {
	if !slices.Contains([]string{"create", "format", "delete", "wipe", "expand", "replace", "eject"}, action) {
		return nil
	}
	out := slices.Clone(r.Disks)
	if l := s.Layout(); l != nil {
		if i := slices.IndexFunc(l.Pools, func(p Pool) bool { return p.ID == r.Pool }); i >= 0 {
			out = append(out, l.Pools[i].Disks...)
			if l.Pools[i].Spare != "" {
				out = append(out, l.Pools[i].Spare)
			}
		}
	}
	return out
}

// request holds the few fields examined here; the rest is forwarded as is to the root component.
type request struct {
	Pool, Name, Level, FS string
	Enc                   bool
	Disks                 []string
}

type result struct {
	Message, Error, Key string
	Pending             bool
}

// HelperText reads a short text from the root component; empty when it cannot be read.
func HelperText(ctx context.Context, path string) string {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://helper/"+path, nil)
	if err != nil {
		return ""
	}
	res, err := helper.Do(req)
	if err != nil {
		return ""
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(res.Body, 256))
	if res.StatusCode != http.StatusOK {
		return ""
	}
	return string(b)
}

// CallHelper makes the root component perform an operation.
func CallHelper(ctx context.Context, action string, body []byte) (out result, err error) {
	err = AskHelper(ctx, action, body, &out)
	return out, err
}

// AskHelper is the same, with the result placed in out.
func AskHelper(ctx context.Context, action string, body []byte, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://helper/"+action, bytes.NewReader(body))
	if err != nil {
		return err
	}
	res, err := helper.Do(req)
	if err != nil {
		slog.Warn("helper", "err", err)
		return errors.New("The system helper isn't responding")
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		var fail struct{ Error string }
		_ = json.NewDecoder(res.Body).Decode(&fail)
		return errors.New(cmp.Or(fail.Error, "The system helper ran into an error"))
	}
	return json.NewDecoder(res.Body).Decode(out)
}

// Poke makes Run refresh immediately, for the setup wizard.
func (s *Service) Poke() { s.poke() }

// poke makes Run refresh immediately.
func (s *Service) poke() {
	select {
	case s.changed <- struct{}{}:
	default:
	}
}

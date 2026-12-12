package vm

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"time"
)

// qmp connects to the VM's management interface and runs fn. It accepts only one connection at a time and disconnects after use.
func qmp(ctx context.Context, socket string, fn func(do func(cmd string, args, out any) error) error) error {
	c, err := (&net.Dialer{Timeout: 2 * time.Second}).DialContext(ctx, "unix", socket)
	if err != nil {
		return errOff
	}
	defer c.Close()
	stop := context.AfterFunc(ctx, func() { _ = c.SetDeadline(time.Now()) })
	defer stop()
	in, out := json.NewDecoder(c), json.NewEncoder(c)
	do := func(cmd string, args, res any) error {
		_ = c.SetDeadline(time.Now().Add(20 * time.Second))
		if ctx.Err() != nil {
			return ctx.Err()
		}
		req := map[string]any{"execute": cmd}
		if args != nil {
			req["arguments"] = args
		}
		if err := out.Encode(req); err != nil {
			return err
		}
		for {
			var r struct {
				Return json.RawMessage
				Error  *struct{ Desc string }
			}
			if err := in.Decode(&r); err != nil {
				return err
			}
			switch {
			case r.Error != nil:
				return errors.New(r.Error.Desc)
			case r.Return != nil && res != nil:
				return json.Unmarshal(r.Return, res)
			case r.Return != nil:
				return nil
			} // the rest are events
		}
	}
	_ = c.SetDeadline(time.Now().Add(5 * time.Second))
	var hello struct{ QMP json.RawMessage }
	if err := in.Decode(&hello); err != nil {
		return err
	}
	if err := do("qmp_capabilities", nil, nil); err != nil {
		return err
	}
	return fn(do)
}

var errOff = errors.New("The VM isn't running")

// job runs a command that proceeds in the background, such as a snapshot, and waits for it to finish.
func job(ctx context.Context, do func(string, any, any) error, cmd string, args map[string]any) error {
	id := "yesnas-" + newID()
	args["job-id"] = id
	if err := do(cmd, args, nil); err != nil {
		return err
	}
	for {
		var l []struct{ ID, Status, Error string }
		if err := do("query-jobs", nil, &l); err != nil {
			return err
		}
		for _, j := range l {
			if j.ID == id && j.Status == "concluded" {
				_ = do("job-dismiss", map[string]any{"id": id}, nil)
				if j.Error != "" {
					return errors.New(j.Error)
				}
				return nil
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(300 * time.Millisecond):
		}
	}
}

// guestIP asks the QEMU Guest Agent in the VM; empty when not installed.
func guestIP(ctx context.Context, socket, mac string) string {
	c, err := (&net.Dialer{Timeout: time.Second}).DialContext(ctx, "unix", socket)
	if err != nil {
		return ""
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(2 * time.Second))
	if _, err := c.Write([]byte(`{"execute":"guest-network-get-interfaces"}` + "\n")); err != nil {
		return ""
	}
	var r struct {
		Return []struct {
			MAC string `json:"hardware-address"`
			IPs []struct {
				IP   string `json:"ip-address"`
				Type string `json:"ip-address-type"`
			} `json:"ip-addresses"`
		}
	}
	if json.NewDecoder(c).Decode(&r) != nil {
		return ""
	}
	for _, i := range r.Return {
		for _, a := range i.IPs {
			if i.MAC == mac && a.Type == "ipv4" {
				return a.IP
			}
		}
	}
	return ""
}

// Down asks the VM to shut down and waits for it to stop; called by systemd when the NAS shuts down.
func Down(ctx context.Context, socket string) error {
	c, err := net.Dial("unix", socket)
	if err != nil {
		return nil // already shut down
	}
	_ = c.Close()
	if err := qmp(ctx, socket, func(do func(string, any, any) error) error {
		_ = do("cont", nil, nil) // a suspended VM cannot receive the shutdown signal
		return do("system_powerdown", nil, nil)
	}); err != nil {
		return err
	}
	for ctx.Err() == nil {
		c, err := net.Dial("unix", socket)
		if err != nil {
			return nil
		}
		_ = c.Close()
		time.Sleep(time.Second)
	}
	return ctx.Err()
}

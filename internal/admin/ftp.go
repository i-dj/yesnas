package admin

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"

	"yesnas/internal/shares"
)

const (
	ftpMain = "/etc/proftpd/proftpd.conf"
	ftpDrop = "/etc/proftpd/conf.d/yesnas.conf"
)

var ftpPort = regexp.MustCompile(`(?m)^Port\s+\d+\s*$`)

// ftp changes the FTP (proftpd) port and passive ports and turns the service on or off. After login, users see the shared folders.
func ftp(ctx context.Context, r Request) error {
	if _, err := os.Stat(ftpMain); err != nil {
		return errors.New("The FTP server (proftpd) isn't installed")
	}
	if r.Port < 1 || r.Port > 65535 {
		return errors.New("Port must be between 1 and 65535")
	}
	if r.From != 0 || r.To != 0 {
		if r.From < 1024 || r.To > 65535 || r.From > r.To || r.To-r.From > 2000 {
			return errors.New("Passive ports must be between 1024 and 65535, with at most 2000 of them")
		}
		if r.Port >= r.From && r.Port <= r.To {
			return errors.New("The port can't be in the passive port range")
		}
	}
	main, err := os.ReadFile(ftpMain)
	if err != nil {
		return err
	}
	old, _ := os.ReadFile(ftpDrop)
	next := string(main)
	if ftpPort.MatchString(next) {
		next = ftpPort.ReplaceAllString(next, "Port "+strconv.Itoa(r.Port))
	} else {
		next += "\nPort " + strconv.Itoa(r.Port) + "\n"
	}
	drop := "# Managed by YesNAS: start in the shared folders after signing in\nDefaultChdir " + shares.FTPDir + "\nMaxLoginAttempts 3\n"
	if r.From != 0 {
		drop += fmt.Sprintf("PassivePorts %d %d\n", r.From, r.To)
	}
	if _, err := os.Stat(ftpMain + ".before-yesnas"); err != nil {
		_ = write(ftpMain+".before-yesnas", string(main)) // how it looked before the first change
	}
	undo := func() {
		_ = write(ftpMain, string(main))
		if old == nil {
			_ = os.Remove(ftpDrop)
		} else {
			_ = write(ftpDrop, string(old))
		}
	}
	if err := write(ftpMain, next); err != nil {
		return err
	}
	if err := write(ftpDrop, drop); err != nil {
		undo()
		return err
	}
	if out, err := exec.CommandContext(ctx, "proftpd", "--configtest").CombinedOutput(); err != nil {
		undo()
		return fmt.Errorf("Invalid FTP settings: %s", lastLine(string(out)))
	}
	if r.On {
		allow(ctx, strconv.Itoa(r.Port))
		if r.From != 0 {
			allow(ctx, fmt.Sprintf("%d:%d", r.From, r.To))
		}
		_ = exec.CommandContext(ctx, "systemctl", "enable", "proftpd").Run()
		if out, err := exec.CommandContext(ctx, "systemctl", "restart", "proftpd").CombinedOutput(); err != nil {
			return fmt.Errorf("FTP couldn't start: %s", lastLine(string(out)))
		}
		return nil
	}
	return exec.CommandContext(ctx, "systemctl", "disable", "--now", "proftpd").Run()
}

// allow opens the port when ufw is on, so you don't lose connection after the change.
func allow(ctx context.Context, port string) {
	out, err := exec.CommandContext(ctx, "ufw", "status").Output()
	if err != nil || !strings.Contains(string(out), "Status: active") {
		return
	}
	_ = exec.CommandContext(ctx, "ufw", "allow", port+"/tcp", "comment", "YesNAS").Run()
}

func lastLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.LastIndex(s, "\n"); i >= 0 {
		return s[i+1:]
	}
	return s
}

// sshPort changes the SSH port: open the new port in the firewall first, then change the setting; existing connections are not dropped.
func sshPort(ctx context.Context, port int) error {
	if port < 1 || port > 65535 {
		return errors.New("Port must be between 1 and 65535")
	}
	if out, _ := exec.CommandContext(ctx, "ss", "-ltnpH", "sport", "= :"+strconv.Itoa(port)).Output(); len(strings.TrimSpace(string(out))) > 0 && !strings.Contains(string(out), "sshd") && !strings.Contains(string(out), "systemd") {
		return fmt.Errorf("Port %d is already in use by another program", port)
	}
	allow(ctx, strconv.Itoa(port))
	if err := sshdSet(ctx, map[string]string{"Port": strconv.Itoa(port)}); err != nil {
		return err
	}
	// on Ubuntu SSH is started on demand by ssh.socket, so the port must be regenerated
	if exec.CommandContext(ctx, "systemctl", "is-active", "--quiet", "ssh.socket").Run() == nil {
		_ = exec.CommandContext(ctx, "systemctl", "daemon-reload").Run()
		if out, err := exec.CommandContext(ctx, "systemctl", "restart", "ssh.socket").CombinedOutput(); err != nil {
			return fmt.Errorf("Couldn't change the SSH port: %s", lastLine(string(out)))
		}
	}
	return nil
}

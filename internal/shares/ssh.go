package shares

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"os/user"
	"slices"
	"strconv"
	"strings"
)

// sshDrop is the "accounts not allowed to log in with SSH" written by YesNAS, placed before the system's own settings.
const sshDrop = "/etc/ssh/sshd_config.d/06-yesnas-users.conf"

// accounts in these groups are administrators who can use sudo and are never denied, so you cannot lock yourself out
var sudoers = []string{"sudo", "wheel", "admin", "adm"}

// shell changes accounts created by YesNAS according to whether SSH is allowed: when allowed it gets a home directory and bash; when not, it is set back to no login.
func shell(ctx context.Context, u User, name string) error {
	x, err := user.Lookup(name)
	if err != nil {
		return err
	}
	want, home := "/usr/sbin/nologin", "/nonexistent"
	// when the user name is Chinese or clashes with a system account, the system account name does not match the web one; SSH is not enabled.
	// Administrators of YesNAS are administrators of the system too: they can always log in with SSH
	if (u.SSH || u.Admin) && u.On && name == strings.ToLower(u.Name) {
		want, home = "/bin/bash", "/home/"+name
	}
	if x.HomeDir == home && loginShell(name) == want {
		return nil
	}
	if home != "/nonexistent" {
		uid, _ := strconv.Atoi(x.Uid)
		gid, _ := strconv.Atoi(x.Gid)
		if err := os.MkdirAll(home, 0o700); err != nil {
			return err
		}
		if err := os.Chown(home, uid, gid); err != nil {
			return err
		}
	}
	return exec.CommandContext(ctx, "usermod", "--shell", want, "--home", home, name).Run()
}

func loginShell(name string) string {
	b, _ := os.ReadFile("/etc/passwd")
	for l := range strings.Lines(string(b)) {
		f := strings.Split(strings.TrimSpace(l), ":")
		if len(f) == 7 && f[0] == name {
			return f[6]
		}
	}
	return ""
}

// systemPassword makes accounts created by YesNAS log in to SSH with the same password; a same-named real-person account keeps its own system password.
func systemPassword(ctx context.Context, name, password string) error {
	cmd := exec.CommandContext(ctx, "chpasswd")
	cmd.Stdin = strings.NewReader(name + ":" + password + "\n")
	if out, err := cmd.CombinedOutput(); err != nil {
		slog.Error("chpasswd", "user", name, "err", err, "out", string(out))
		return errors.New("Couldn't set the sign-in password")
	}
	return nil
}

// denySSH denies SSH login to same-named real-person accounts that have no SSH permission; it is checked after the change and restored if wrong.
func denySSH(ctx context.Context, users []User) error {
	var deny []string
	for _, u := range users {
		name := u.linked()
		if name == "" || u.Admin || u.SSH && u.On || canSudo(name) {
			continue
		}
		deny = append(deny, name)
	}
	slices.Sort(deny)
	want := ""
	if len(deny) > 0 {
		want = "# Managed by YesNAS: these accounts have no SSH access\nDenyUsers " + strings.Join(deny, " ") + "\n"
	}
	old, err := os.ReadFile(sshDrop)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if string(old) == want {
		return nil
	}
	if want == "" {
		err = os.Remove(sshDrop)
	} else {
		err = os.WriteFile(sshDrop, []byte(want), 0o644)
	}
	if err != nil {
		return err
	}
	if out, err := exec.CommandContext(ctx, "sshd", "-t").CombinedOutput(); err != nil {
		if old == nil {
			_ = os.Remove(sshDrop)
		} else {
			_ = os.WriteFile(sshDrop, old, 0o644)
		}
		return fmt.Errorf("Invalid SSH settings: %s", strings.TrimSpace(string(out)))
	}
	return exec.CommandContext(ctx, "systemctl", "reload", "ssh").Run()
}

// adminGroup is the group whose members can use sudo with their own password (Ubuntu's sudoers)
const adminGroup = "sudo"

// sudo puts a YesNAS administrator's system account in the sudo group; drop takes others out of it,
// only for accounts YesNAS made, never for one the system or a person set up.
func sudo(ctx context.Context, name string, admin, drop bool) error {
	in := false
	b, _ := os.ReadFile("/etc/group")
	for l := range strings.Lines(string(b)) {
		if f := strings.Split(strings.TrimSpace(l), ":"); len(f) == 4 && f[0] == adminGroup {
			in = slices.Contains(strings.Split(f[3], ","), name)
		}
	}
	switch {
	case admin && !in:
		return exec.CommandContext(ctx, "usermod", "-aG", adminGroup, name).Run()
	case !admin && in && drop:
		return exec.CommandContext(ctx, "gpasswd", "-d", name, adminGroup).Run()
	}
	return nil
}

func canSudo(name string) bool {
	x, err := user.Lookup(name)
	if err != nil {
		return true // if it cannot be found, assume administrator; better not to deny
	}
	ids, err := x.GroupIds()
	if err != nil {
		return true
	}
	for _, id := range ids {
		if g, err := user.LookupGroupId(id); err == nil && slices.Contains(sudoers, g.Name) {
			return true
		}
	}
	return false
}

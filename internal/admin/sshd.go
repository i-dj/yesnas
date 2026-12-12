package admin

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
)

// sshdSet changes a few items in YesNAS's own SSH settings file and keeps the rest; it checks after changing and reverts if wrong.
// The file name starts with 05, ranking before the system's 50-cloud-init.conf; sshd uses whichever it reads first.
func sshdSet(ctx context.Context, set map[string]string) error {
	old, err := os.ReadFile(sshdDrop)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	keep := map[string]string{}
	var order []string
	sc := bufio.NewScanner(strings.NewReader(string(old)))
	for sc.Scan() {
		k, v, ok := strings.Cut(strings.TrimSpace(sc.Text()), " ")
		if ok && !strings.HasPrefix(k, "#") {
			keep[k] = strings.TrimSpace(v)
			order = append(order, k)
		}
	}
	for k, v := range set {
		if _, ok := keep[k]; !ok {
			order = append(order, k)
		}
		keep[k] = v
	}
	var b strings.Builder
	b.WriteString("# Managed by YesNAS\n")
	for _, k := range order {
		fmt.Fprintf(&b, "%s %s\n", k, keep[k])
	}
	if err := write(sshdDrop, b.String()); err != nil {
		return err
	}
	if out, err := exec.CommandContext(ctx, "sshd", "-t").CombinedOutput(); err != nil {
		if old == nil {
			_ = os.Remove(sshdDrop)
		} else {
			_ = write(sshdDrop, string(old))
		}
		return fmt.Errorf("Invalid SSH settings: %s", strings.TrimSpace(string(out)))
	}
	return exec.CommandContext(ctx, "systemctl", "reload", "ssh").Run()
}

// keysOnly allows key login only. It does nothing if an administrator has no key yet, so nobody gets locked out.
func keysOnly(ctx context.Context) error {
	accts, err := accounts()
	if err != nil {
		return err
	}
	var no []string
	for _, a := range accts {
		if a.Admin && a.Login && a.Name != "root" && !hasKeys(a.Home) {
			no = append(no, a.Name)
		}
	}
	if len(no) > 0 {
		return errors.New(strings.Join(no, ", ") + " has no SSH key yet and couldn't sign in after this change. Add a key first")
	}
	return sshdSet(ctx, map[string]string{"PasswordAuthentication": "no", "KbdInteractiveAuthentication": "no", "PermitRootLogin": "no"})
}

func hasKeys(home string) bool {
	for _, n := range []string{"authorized_keys", "authorized_keys2"} {
		b, err := os.ReadFile(home + "/.ssh/" + n)
		if t := string(b); err == nil && (strings.Contains(t, "ssh-") || strings.Contains(t, "ecdsa-") || strings.Contains(t, "sk-")) {
			return true
		}
	}
	return false
}

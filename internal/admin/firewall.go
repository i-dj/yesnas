package admin

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os/exec"
	"strings"

	"yesnas/internal/sys"
)

// Bans use their own nftables table and drop in prerouting, so ports sent to containers are blocked too; ufw rules are not touched.
const table = `table inet yesnas {
	set ban4 { type ipv4_addr; flags timeout; }
	set ban6 { type ipv6_addr; flags timeout; }
	chain pre {
		type filter hook prerouting priority -200; policy accept;
		ip saddr @ban4 drop
		ip6 saddr @ban6 drop
	}
}
`

func ensureTable(ctx context.Context) error {
	if exec.CommandContext(ctx, "nft", "list", "table", "inet", "yesnas").Run() == nil {
		return nil
	}
	cmd := exec.CommandContext(ctx, "nft", "-f", "-")
	cmd.Stdin = strings.NewReader(table)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("Firewall: %s", strings.TrimSpace(string(out)))
	}
	return nil
}

func banSet(ip string) (string, string, error) {
	a := net.ParseIP(ip)
	if a == nil || a.IsLoopback() || a.IsUnspecified() || a.IsMulticast() {
		return "", "", errors.New("Invalid IP address")
	}
	if a.To4() != nil {
		return "ban4", a.To4().String(), nil
	}
	return "ban6", a.String(), nil
}

// ban bans ip; with minutes 0 the ban lasts until lifted.
func ban(ctx context.Context, ip string, minutes int) error {
	set, addr, err := banSet(ip)
	if err != nil {
		return err
	}
	if err := ensureTable(ctx); err != nil {
		return err
	}
	_ = unban(ctx, ip) // restart the timer if already banned
	el := addr
	if minutes > 0 {
		el += fmt.Sprintf(" timeout %dm", minutes)
	}
	return sys.Run(ctx, "nft", "add", "element", "inet", "yesnas", set, "{ "+el+" }")
}

func unban(ctx context.Context, ip string) error {
	set, addr, err := banSet(ip)
	if err != nil {
		return err
	}
	if exec.CommandContext(ctx, "nft", "list", "table", "inet", "yesnas").Run() != nil {
		return nil
	}
	_ = exec.CommandContext(ctx, "nft", "delete", "element", "inet", "yesnas", set, "{ "+addr+" }").Run() // it was not banned anyway
	return nil
}

const sshdDrop = "/etc/ssh/sshd_config.d/05-yesnas.conf"

// sshdKeys keeps only the few items the security check needs.
func sshdKeys(all string) string {
	var out []string
	for l := range strings.Lines(all) {
		k, _, _ := strings.Cut(l, " ")
		switch k {
		case "permitrootlogin", "passwordauthentication", "port", "pubkeyauthentication", "permitemptypasswords":
			out = append(out, strings.TrimSpace(l))
		}
	}
	return strings.Join(out, "\n")
}

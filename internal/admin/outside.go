package admin

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"slices"
	"strings"
)

// home addresses; not blocked even when remote access is restricted.
// 100.64.0.0/10 is left out: it is also carrier-grade NAT, shared with strangers. A system Tailscale is let in by its interface.
var (
	home4 = []string{"10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "169.254.0.0/16", "127.0.0.0/8"}
	home6 = []string{"fc00::/7", "fe80::/10", "::1"}
)

// outsideScript is the remote-access rule set: when on, remote hosts can only open new connections to the ports in ports; existing connections and traffic to other machines are left alone.
// Like bans it hooks into prerouting, earlier than Docker's destination rewrite, so ports sent to containers are blocked too.
func outsideScript(on bool, ports []int) (string, error) {
	if len(ports) > 64 {
		return "", errors.New("Too many ports")
	}
	var list []string
	for _, p := range ports {
		if p < 1 || p > 65535 {
			return "", fmt.Errorf("Invalid port %d", p)
		}
		if s := fmt.Sprint(p); !slices.Contains(list, s) {
			list = append(list, s)
		}
	}
	var b strings.Builder
	b.WriteString(`add chain inet yesnas outside { type filter hook prerouting priority -150; policy accept; }
add set inet yesnas home4 { type ipv4_addr; flags interval; }
add set inet yesnas home6 { type ipv6_addr; flags interval; }
add set inet yesnas open { type inet_service; }
flush chain inet yesnas outside
flush set inet yesnas home4
flush set inet yesnas home6
flush set inet yesnas open
`)
	fmt.Fprintf(&b, "add element inet yesnas home4 { %s }\n", strings.Join(home4, ", "))
	fmt.Fprintf(&b, "add element inet yesnas home6 { %s }\n", strings.Join(home6, ", "))
	if len(list) > 0 {
		fmt.Fprintf(&b, "add element inet yesnas open { %s }\n", strings.Join(list, ", "))
	}
	if on {
		for _, r := range []string{
			"fib daddr type != local return",
			"ct state != new return",
			`iifname "tailscale0" return`,
			"ip saddr @home4 return",
			"ip6 saddr @home6 return",
			"tcp dport @open return",
			"udp dport @open return",
			"meta l4proto { tcp, udp } drop",
		} {
			b.WriteString("add rule inet yesnas outside " + r + "\n")
		}
	}
	return b.String(), nil
}

func outside(ctx context.Context, on bool, ports []int) error {
	script, err := outsideScript(on, ports)
	if err != nil {
		return err
	}
	if err := ensureTable(ctx); err != nil {
		return err
	}
	cmd := exec.CommandContext(ctx, "nft", "-f", "-")
	cmd.Stdin = strings.NewReader(script)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("Firewall: %s", strings.TrimSpace(string(out)))
	}
	return nil
}

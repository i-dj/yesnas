package vmhost

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sys/unix"
)

// Link is the internal network card the NAS uses to reach VMs with their own IP.
//
// A VM's network card attaches directly to the physical card and cannot see the NAS itself, so a second interface is split off the same physical card for the NAS.
// It has no IP of its own, only routes to each VM; it is invisible to other devices on the LAN, and the NAS's original network settings do not change.
const Link = "yvhost"

// uplink is the network card and address the NAS uses to get online.
type uplink struct {
	dev string
	ip  netip.Prefix
	gw  netip.Addr
}

func (u uplink) String() string { return fmt.Sprintf("%s %s %s", u.dev, u.ip, u.gw) }

// fits says ip can be a VM's: on the same subnet as the NAS, and not the NAS, router or broadcast address.
func (u uplink) fits(ip netip.Addr) bool {
	if !ip.Is4() || !u.ip.Contains(ip) || ip == u.ip.Addr() || ip == u.gw || ip == u.ip.Masked().Addr() {
		return false
	}
	next := ip.Next()
	return next.IsValid() && u.ip.Contains(next) // the last one is the broadcast address
}

func ipCmd(ctx context.Context, args ...string) error {
	if b, err := exec.CommandContext(ctx, "ip", args...).CombinedOutput(); err != nil {
		return fmt.Errorf("ip %s: %s", strings.Join(args, " "), bytes.TrimSpace(b))
	}
	return nil
}

func ipJSON(ctx context.Context, out any, args ...string) error {
	b, err := exec.CommandContext(ctx, "ip", append([]string{"-j", "-4"}, args...)...).Output()
	if err != nil {
		return err
	}
	return json.Unmarshal(b, out)
}

func findUplink(ctx context.Context) (u uplink, err error) {
	var routes []struct{ Dev, Gateway, Prefsrc string }
	if err := ipJSON(ctx, &routes, "route", "show", "default"); err != nil {
		return u, err
	}
	if len(routes) == 0 {
		return u, errors.New("no default route")
	}
	u.dev = routes[0].Dev
	u.gw, _ = netip.ParseAddr(routes[0].Gateway)
	var links []struct {
		Addr []struct {
			Local     string
			Prefixlen int
			Scope     string
		} `json:"addr_info"`
	}
	if err := ipJSON(ctx, &links, "addr", "show", "dev", u.dev); err != nil {
		return u, err
	}
	for _, l := range links {
		for _, a := range l.Addr {
			ip, err := netip.ParseAddr(a.Local)
			if err == nil && a.Scope == "global" && (routes[0].Prefsrc == "" || routes[0].Prefsrc == a.Local) {
				u.ip = netip.PrefixFrom(ip, a.Prefixlen)
				return u, nil
			}
		}
	}
	return u, errors.New("no address on " + u.dev)
}

// taps are the MACs of network cards that VMs are using.
func taps() map[string]bool {
	nics, _ := filepath.Glob("/sys/class/net/yv????????")
	want := map[string]string{}
	for _, n := range nics {
		i, mac := read(n, "ifindex"), read(n, "address")
		if i != "" && macOK.MatchString(mac) {
			want["/dev/tap"+i] = mac
		}
	}
	out := map[string]bool{}
	if len(want) == 0 {
		return out
	}
	procs, _ := filepath.Glob("/proc/[0-9]*/fd")
	for _, p := range procs {
		fds, _ := os.ReadDir(p)
		for _, f := range fds {
			if to, _ := os.Readlink(filepath.Join(p, f.Name())); want[to] != "" {
				out[want[to]] = true
			}
		}
	}
	return out
}

// Neighbors are the VMs reachable through the internal card, MAC to IP.
func Neighbors() map[string]string {
	b, _ := os.ReadFile("/proc/net/arp")
	out := map[string]string{}
	for l := range strings.Lines(string(b)) {
		if f := strings.Fields(l); len(f) == 6 && f[5] == Link {
			out[f[3]] = f[0]
		}
	}
	return out
}

type lan struct {
	up    uplink
	taps  map[string]bool
	fd    int
	dhcp  int
	tried map[string]time.Time // MACs and IPs just handled
}

// Watch lets VMs with their own IP and the NAS reach each other while they are running.
func Watch(ctx context.Context) {
	l := &lan{fd: -1, dhcp: -1, tried: map[string]time.Time{}}
	defer l.close()
	last := ""
	for ctx.Err() == nil {
		err := l.tend(ctx)
		if now := fmt.Sprint(err); now != last && ctx.Err() == nil { // the same problem is logged only once
			if last = now; err != nil {
				slog.Warn("vm link", "err", err)
			}
		}
		l.listen(ctx, 5*time.Second)
	}
}

func (l *lan) close() {
	if l.fd >= 0 {
		_ = unix.Close(l.fd)
		l.fd = -1
	}
	if l.dhcp >= 0 {
		_ = unix.Close(l.dhcp)
		l.dhcp = -1
	}
}

// tend creates or removes the internal card according to the current situation, and cleans up VMs that have shut down.
func (l *lan) tend(ctx context.Context) error {
	l.taps = taps()
	_, err := os.Stat("/sys/class/net/" + Link)
	exists := err == nil
	if len(l.taps) == 0 {
		l.close()
		if exists {
			return ipCmd(ctx, "link", "del", Link)
		}
		return nil
	}
	up, err := findUplink(ctx)
	if err != nil {
		return err
	}
	l.up = up
	if exists && read("/sys/class/net", Link, "ifalias") != up.String() { // the NAS changed network card or IP
		l.close()
		if err := ipCmd(ctx, "link", "del", Link); err != nil {
			return err
		}
		exists = false
	}
	if !exists {
		l.close()
		if err := build(ctx, up); err != nil {
			_ = ipCmd(ctx, "link", "del", Link)
			return err
		}
	}
	if l.fd < 0 {
		if l.fd, err = arpSocket(); err != nil {
			l.fd = -1
			return err
		}
	}
	if l.dhcp < 0 {
		if l.dhcp, err = dhcpSocket(); err != nil {
			l.dhcp = -1
			return err
		}
	}
	for mac, ip := range Neighbors() {
		if !l.taps[mac] {
			forget(ctx, ip)
		}
	}
	return nil
}

func build(ctx context.Context, up uplink) error {
	if err := ipCmd(ctx, "link", "add", "link", up.dev, "name", Link, "type", "macvlan", "mode", "bridge"); err != nil {
		return err
	}
	// answer only the VMs' queries: otherwise other devices on the LAN would record the NAS's IP on this card
	for k, v := range map[string]string{"ipv4/conf/" + Link + "/arp_filter": "1", "ipv4/conf/" + Link + "/rp_filter": "2", "ipv4/conf/" + Link + "/send_redirects": "0", "ipv6/conf/" + Link + "/disable_ipv6": "1"} {
		if err := os.WriteFile("/proc/sys/net/"+k, []byte(v), 0o644); err != nil && !(os.IsNotExist(err) && strings.HasPrefix(k, "ipv6")) {
			return err
		}
	}
	if err := ipCmd(ctx, "link", "set", Link, "alias", up.String()); err != nil {
		return err
	}
	return ipCmd(ctx, "link", "set", Link, "up")
}

func arpSocket() (int, error) {
	i, err := net.InterfaceByName(Link)
	if err != nil {
		return -1, err
	}
	const arp = unix.ETH_P_ARP>>8 | unix.ETH_P_ARP&0xff<<8 // network byte order
	fd, err := unix.Socket(unix.AF_PACKET, unix.SOCK_RAW|unix.SOCK_CLOEXEC|unix.SOCK_NONBLOCK, 0)
	if err != nil {
		return -1, err
	}
	if err := unix.Bind(fd, &unix.SockaddrLinklayer{Protocol: arp, Ifindex: i.Index}); err != nil {
		_ = unix.Close(fd)
		return -1, err
	}
	return fd, nil
}

// listen learns a VM's IP from the ARP it sends, and answers VMs with a fixed IP.
func (l *lan) listen(ctx context.Context, most time.Duration) {
	if l.fd < 0 {
		select {
		case <-ctx.Done():
		case <-time.After(most):
		}
		return
	}
	buf := make([]byte, 2000)
	for end := time.Now().Add(most); ctx.Err() == nil; {
		left := time.Until(end)
		if left <= 0 {
			return
		}
		p := []unix.PollFd{{Fd: int32(l.fd), Events: unix.POLLIN}, {Fd: int32(l.dhcp), Events: unix.POLLIN}} // -1 when absent, which is skipped
		if n, err := unix.Poll(p, int(min(left, time.Second).Milliseconds())+1); n <= 0 {
			if err != nil && err != unix.EINTR {
				time.Sleep(time.Second)
			}
			continue
		}
		if p[1].Revents != 0 {
			if n, _, err := unix.Recvfrom(l.dhcp, buf, 0); err == nil {
				l.serve(buf[:n])
			}
		}
		if p[0].Revents == 0 {
			continue
		}
		n, _, err := unix.Recvfrom(l.fd, buf, 0)
		if err != nil { // the network card is gone; rebuild next round
			l.close()
			time.Sleep(time.Second)
			return
		}
		if mac, ip, ok := sender(buf[:n]); ok {
			l.learn(ctx, mac, ip)
		}
	}
}

// sender is the sender of an ARP packet; the MAC in the Ethernet header and in the ARP must match.
func sender(b []byte) (mac string, ip netip.Addr, ok bool) {
	if len(b) < 42 || !bytes.Equal(b[12:20], []byte{8, 6, 0, 1, 8, 0, 6, 4}) || !bytes.Equal(b[6:12], b[22:28]) {
		return "", ip, false
	}
	return net.HardwareAddr(b[6:12]).String(), netip.AddrFrom4([4]byte(b[28:32])), true
}

func (l *lan) learn(ctx context.Context, mac string, ip netip.Addr) {
	if !l.taps[mac] || !l.up.fits(ip) {
		return
	}
	known := Neighbors()
	if known[mac] == ip.String() {
		return
	}
	for m, x := range known {
		if x == ip.String() && m != mac {
			return // already another VM's
		}
	}
	k := mac + " " + ip.String()
	if time.Since(l.tried[k]) < 30*time.Second {
		return
	}
	if len(l.tried) > 1000 {
		clear(l.tried)
	}
	l.tried[k] = time.Now()
	if other := l.owner(ctx, ip); other != "" && other != mac {
		slog.Warn("vm link: address in use", "ip", ip, "vm", mac, "by", other)
		return
	}
	if old := known[mac]; old != "" {
		forget(ctx, old)
	}
	// pin the matching MAC so the NAS does not broadcast queries on this card
	err := ipCmd(ctx, "neigh", "replace", ip.String(), "lladdr", mac, "dev", Link, "nud", "permanent")
	if err == nil {
		err = ipCmd(ctx, "route", "replace", ip.String()+"/32", "dev", Link, "src", l.up.ip.Addr().String())
	}
	if err != nil {
		forget(ctx, ip.String())
		slog.Warn("vm link", "err", err)
		return
	}
	delete(l.tried, k)
	slog.Info("vm link", "vm", mac, "ip", ip)
}

// owner asks the LAN who is using this IP, so a VM does not grab another device's address.
func (l *lan) owner(ctx context.Context, ip netip.Addr) string {
	_ = ipCmd(ctx, "neigh", "flush", "to", ip.String(), "dev", l.up.dev)
	_ = exec.CommandContext(ctx, "ping", "-n", "-c", "1", "-W", "1", "-I", l.up.dev, ip.String()).Run()
	b, _ := os.ReadFile("/proc/net/arp")
	for row := range strings.Lines(string(b)) {
		if f := strings.Fields(row); len(f) == 6 && f[0] == ip.String() && f[5] == l.up.dev {
			if flags, _ := strconv.ParseInt(f[2], 0, 32); flags&2 != 0 {
				return f[3]
			}
		}
	}
	return ""
}

func forget(ctx context.Context, ip string) {
	_ = ipCmd(ctx, "route", "del", ip+"/32", "dev", Link)
	_ = ipCmd(ctx, "neigh", "del", ip, "dev", Link)
}

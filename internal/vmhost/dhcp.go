package vmhost

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/sys/unix"
)

// Manually set IP: the VM asks the router for an address as usual, but the NAS answers, and the router's answer is blocked at the VM's network card.
// Nothing needs changing inside the VM. The IP is stored on the card's alias and persists after the component restarts.

// answerMAC is the sender address the NAS answers with; the rule that blocks the router lets it through.
var answerMAC = net.HardwareAddr{0x02, 0x79, 0x65, 0x73, 0x6e, 0x61}

// pin fixes a network card's IP; empty cancels it.
func pin(ctx context.Context, name, ip string) error {
	_ = exec.CommandContext(ctx, "tc", "qdisc", "del", "dev", name, "clsact").Run()
	if err := ipCmd(ctx, "link", "set", "dev", name, "alias", ip); err != nil || ip == "" {
		return err
	}
	for _, args := range []string{
		"qdisc add dev " + name + " clsact",
		"filter add dev " + name + " ingress prio 1 protocol ip flower src_mac " + answerMAC.String() + " action pass",
		"filter add dev " + name + " ingress prio 2 protocol ip flower ip_proto udp dst_port 68 action drop",
	} {
		if b, err := exec.CommandContext(ctx, "tc", strings.Fields(args)...).CombinedOutput(); err != nil {
			return fmt.Errorf("tc %s: %s", args, bytes.TrimSpace(b))
		}
	}
	return nil
}

// fixed checks whether the IP is usable; when the VM is running it is applied immediately, and the VM gets it the next time it asks for an address.
func fixed(ctx context.Context, name, mac, want string) error {
	if want != "" {
		ip, err := netip.ParseAddr(want)
		if err != nil {
			return errors.New("Invalid IP address")
		}
		up, err := findUplink(ctx)
		if err != nil {
			return errors.New("The NAS isn't connected to a network")
		}
		if !up.fits(ip) {
			return fmt.Errorf("Must be in the same subnet as the NAS (%s), and can't be the IP of the NAS or the router", up.ip.Masked())
		}
		for m, x := range Neighbors() {
			if x == want && m != mac {
				return errors.New("Another VM is using this IP")
			}
		}
		if other := (&lan{up: up}).owner(ctx, ip); other != "" && other != mac {
			return errors.New("Another device on the local network is using this IP")
		}
	}
	if _, err := net.InterfaceByName(name); err != nil {
		return nil
	}
	if err := pin(ctx, name, want); err != nil {
		slog.Error("pin vm address", "err", err)
		return errors.New("Couldn't apply the setting")
	}
	return nil
}

// pinned are the network cards with a fixed IP, MAC to IP.
func pinned() map[string]netip.Addr {
	out := map[string]netip.Addr{}
	nics, _ := filepath.Glob("/sys/class/net/yv????????")
	for _, n := range nics {
		if ip, err := netip.ParseAddr(read(n, "ifalias")); err == nil {
			out[read(n, "address")] = ip
		}
	}
	return out
}

// dhcpSocket receives and sends only packets addressed to the DHCP server.
func dhcpSocket() (int, error) {
	i, err := net.InterfaceByName(Link)
	if err != nil {
		return -1, err
	}
	fd, err := unix.Socket(unix.AF_PACKET, unix.SOCK_RAW|unix.SOCK_CLOEXEC|unix.SOCK_NONBLOCK, 0)
	if err != nil {
		return -1, err
	}
	f := []unix.SockFilter{
		{Code: unix.BPF_LD | unix.BPF_B | unix.BPF_ABS, K: 23},
		{Code: unix.BPF_JMP | unix.BPF_JEQ | unix.BPF_K, K: unix.IPPROTO_UDP, Jf: 6},
		{Code: unix.BPF_LD | unix.BPF_H | unix.BPF_ABS, K: 20},
		{Code: unix.BPF_JMP | unix.BPF_JSET | unix.BPF_K, K: 0x1fff, Jt: 4}, // fragment
		{Code: unix.BPF_LDX | unix.BPF_B | unix.BPF_MSH, K: 14},
		{Code: unix.BPF_LD | unix.BPF_H | unix.BPF_IND, K: 16},
		{Code: unix.BPF_JMP | unix.BPF_JEQ | unix.BPF_K, K: 67, Jf: 1},
		{Code: unix.BPF_RET | unix.BPF_K, K: 2000},
		{Code: unix.BPF_RET | unix.BPF_K},
	}
	err = unix.SetsockoptSockFprog(fd, unix.SOL_SOCKET, unix.SO_ATTACH_FILTER, &unix.SockFprog{Len: uint16(len(f)), Filter: &f[0]})
	if err == nil {
		const ip4 = unix.ETH_P_IP>>8 | unix.ETH_P_IP&0xff<<8
		err = unix.Bind(fd, &unix.SockaddrLinklayer{Protocol: ip4, Ifindex: i.Index})
	}
	if err != nil {
		_ = unix.Close(fd)
		return -1, err
	}
	return fd, nil
}

const (
	discover = 1
	offer    = 2
	request  = 3
	ack      = 5
	nak      = 6
)

var cookie = []byte{99, 130, 83, 99}

// answer is the reply to a VM asking for an address; empty when it should not answer.
func answer(b []byte, pins map[string]netip.Addr, up uplink, dns []netip.Addr) []byte {
	if len(b) < 14+20+8+240 || b[12] != 8 || b[13] != 0 {
		return nil
	}
	head := 14 + int(b[14]&15)*4 + 8
	if len(b) < head+240 {
		return nil
	}
	p, mac := b[head:], b[6:12]
	ip, ok := pins[net.HardwareAddr(mac).String()]
	if !ok || !up.fits(ip) || p[0] != 1 || p[1] != 1 || p[2] != 6 || !bytes.Equal(p[28:34], mac) || !bytes.Equal(p[236:240], cookie) {
		return nil
	}
	opt := map[byte][]byte{}
	for o := p[240:]; len(o) > 1 && o[0] != 255; {
		if o[0] == 0 {
			o = o[1:]
			continue
		}
		n := 2 + int(o[1])
		if len(o) < n {
			break
		}
		opt[o[0]] = o[2:n]
		o = o[n:]
	}
	me, want := up.ip.Addr().As4(), ip.As4()
	kind := byte(offer)
	switch k := opt[53]; {
	case len(k) == 1 && k[0] == discover:
	case len(k) == 1 && k[0] == request:
		if id := opt[54]; id != nil && !bytes.Equal(id, me[:]) {
			return nil
		}
		asked := opt[50]
		if asked == nil {
			asked = p[12:16]
		}
		kind = ack
		if !bytes.Equal(asked, want[:]) {
			kind = nak
		}
	default:
		return nil
	}
	r := make([]byte, 240)
	r[0], r[1], r[2] = 2, 1, 6
	copy(r[4:8], p[4:8])
	copy(r[10:12], p[10:12])
	copy(r[28:44], p[28:44])
	copy(r[236:], cookie)
	add := func(code byte, v []byte) { r = append(append(r, code, byte(len(v))), v...) }
	add(53, []byte{kind})
	add(54, me[:])
	to := [4]byte{255, 255, 255, 255}
	if kind != nak {
		copy(r[16:20], want[:])
		add(51, binary.BigEndian.AppendUint32(nil, 86400))
		add(1, net.CIDRMask(up.ip.Bits(), 32))
		if up.gw.Is4() {
			gw := up.gw.As4()
			add(3, gw[:])
		}
		var d []byte
		for _, x := range dns {
			a := x.As4()
			d = append(d, a[:]...)
		}
		if d != nil {
			add(6, d)
		}
		if p[10]&0x80 == 0 {
			to = want
		}
	}
	r = append(r, 255)
	for len(r) < 300 {
		r = append(r, 0)
	}
	h := []byte{0x45, 0, 0, 0, 0, 0, 0, 0, 64, 17, 0, 0}
	binary.BigEndian.PutUint16(h[2:], uint16(28+len(r)))
	h = append(append(h, me[:]...), to[:]...)
	sum := uint32(0)
	for i := 0; i < 20; i += 2 {
		sum += uint32(binary.BigEndian.Uint16(h[i:]))
	}
	for sum > 0xffff {
		sum = sum>>16 + sum&0xffff
	}
	binary.BigEndian.PutUint16(h[10:], ^uint16(sum))
	udp := []byte{0, 67, 0, 68, 0, 0, 0, 0}
	binary.BigEndian.PutUint16(udp[4:], uint16(8+len(r)))
	return bytes.Join([][]byte{mac, answerMAC, {8, 0}, h, udp, r}, nil)
}

// resolvers are the DNS servers the NAS itself uses; the router if there are none.
func resolvers(up uplink) (out []netip.Addr) {
	b, _ := os.ReadFile("/run/systemd/resolve/resolv.conf")
	for l := range strings.Lines(string(b)) {
		if f := strings.Fields(l); len(f) > 1 && f[0] == "nameserver" && len(out) < 3 {
			if ip, err := netip.ParseAddr(f[1]); err == nil && ip.Is4() && !ip.IsLoopback() {
				out = append(out, ip)
			}
		}
	}
	if len(out) == 0 && up.gw.Is4() {
		out = append(out, up.gw)
	}
	return out
}

func (l *lan) serve(b []byte) {
	r := answer(b, pinned(), l.up, resolvers(l.up))
	i, err := net.InterfaceByName(Link)
	if r == nil || err != nil {
		return
	}
	to := &unix.SockaddrLinklayer{Ifindex: i.Index, Halen: 6}
	copy(to.Addr[:], r[:6])
	if err := unix.Sendto(l.dhcp, r, 0, to); err != nil && time.Since(l.tried["dhcp"]) > time.Minute {
		l.tried["dhcp"] = time.Now()
		slog.Warn("vm dhcp", "err", err)
	}
}

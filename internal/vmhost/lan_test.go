package vmhost

import (
	"bytes"
	"context"
	"fmt"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

func TestFits(t *testing.T) {
	u := uplink{"eth0", netip.MustParsePrefix("192.168.1.3/24"), netip.MustParseAddr("192.168.1.1")}
	for ip, want := range map[string]bool{"192.168.1.50": true, "192.168.1.254": true, "192.168.1.1": false, "192.168.1.3": false, "192.168.1.0": false, "192.168.1.255": false, "192.168.2.5": false, "0.0.0.0": false} {
		if u.fits(netip.MustParseAddr(ip)) != want {
			t.Error(ip)
		}
	}
}

func arpFrame(op byte, mac, dst net.HardwareAddr, from, to string) []byte {
	a, b := netip.MustParseAddr(from).As4(), netip.MustParseAddr(to).As4()
	return bytes.Join([][]byte{dst, mac, {8, 6, 0, 1, 8, 0, 6, 4, 0, op}, mac, a[:], make([]byte, 6), b[:], make([]byte, 18)}, nil)
}

// Changes the network; run as root only in a temporary VM: YESNAS_TEST_LAN=1.
func TestLink(t *testing.T) {
	if os.Getenv("YESNAS_TEST_LAN") == "" {
		t.Skip()
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	sh := func(c string) string {
		b, err := exec.Command("sh", "-ec", `ip() { /bin/ip "$@"; }; `+c).CombinedOutput()
		if err != nil {
			t.Fatalf("%s: %v %s", c, err, b)
		}
		return string(b)
	}
	// eth is the NAS's network card; the other end, lan, is in a separate namespace, acting as the router .1 and another computer .20
	sh(`ip link set lo up; ip netns add lan; ip link add eth type veth peer name far netns lan
ip addr add 10.9.0.3/24 dev eth; ip link set eth up
ip -n lan addr add 10.9.0.1/24 dev far; ip -n lan addr add 10.9.0.20/24 dev far; ip -n lan link set far up; ip route add default via 10.9.0.1`)
	mac, _ := net.ParseMAC("52:54:00:00:00:01")
	dev, err := Host{}.tap(ctx, "yvaaaaaaaa", mac.String())
	if err != nil {
		t.Fatal(err)
	}
	fd, err := unix.Open(dev, unix.O_RDWR|unix.O_NONBLOCK, 0)
	if err != nil {
		t.Fatal(err)
	}
	f := os.NewFile(uintptr(fd), dev)
	ifr, _ := unix.NewIfreq("yvaaaaaaaa")
	ifr.SetUint16(unix.IFF_TAP | unix.IFF_NO_PI)
	if err := unix.IoctlIfreq(fd, unix.TUNSETIFF, ifr); err != nil {
		t.Fatal(err)
	}
	frames := make(chan []byte, 1000)
	go func() {
		for {
			b := make([]byte, 2000)
			n, err := f.Read(b)
			if err != nil {
				return
			}
			select {
			case frames <- b[:n]:
			default:
			}
		}
	}()
	far := strings.TrimSpace(sh("cat /sys/class/net/eth/address"))
	go Watch(ctx)
	time.Sleep(2 * time.Second)
	if _, err := os.Stat("/sys/class/net/" + Link); err != nil {
		t.Fatal("no link")
	}
	ask := func(from string) net.HardwareAddr { // the VM asks for the NAS's MAC, asking a few times like a real system
		for range 5 {
			_, _ = f.Write(arpFrame(1, mac, net.HardwareAddr{255, 255, 255, 255, 255, 255}, from, "10.9.0.3"))
			for end := time.After(time.Second); ; {
				select {
				case b := <-frames:
					if len(b) >= 42 && b[12] == 8 && b[13] == 6 && b[21] == 2 && bytes.Equal(b[28:32], []byte{10, 9, 0, 3}) {
						return net.HardwareAddr(b[22:28])
					}
					continue
				case <-end:
				}
				break
			}
		}
		return nil
	}
	for _, bad := range []string{"10.9.0.1", "10.9.0.20"} { // the IPs of the router and the other computer must not be grabbed
		if got := ask(bad); got != nil {
			t.Error("answered for", bad, got)
		}
		if r := sh("ip route get " + bad); !strings.Contains(r, "dev eth") {
			t.Error("hijacked", r)
		}
	}
	nas := ask("10.9.0.50")
	if nas == nil || nas.String() == far {
		t.Fatal("no answer", nas, sh("ip a; ip r; ip n"))
	}
	if r := sh("ip route get 10.9.0.50"); !strings.Contains(r, "dev "+Link+" src 10.9.0.3") {
		t.Error(r)
	}
	if n := Neighbors(); n[mac.String()] != "10.9.0.50" {
		t.Error(n)
	}
	// packets the NAS sends to the VM really arrive
	go func() { _ = exec.Command("ping", "-c", "2", "-W", "1", "10.9.0.50").Run() }()
	got := false
	for end := time.After(3 * time.Second); !got; {
		select {
		case b := <-frames:
			got = len(b) > 34 && b[12] == 8 && b[13] == 0 && bytes.Equal(b[0:6], mac) && bytes.Equal(b[6:12], nas) && b[23] == 1 && bytes.Equal(b[30:34], []byte{10, 9, 0, 50})
			continue
		case <-end:
		}
		break
	}
	if !got {
		t.Error("ping did not reach the vm")
	}
	// the other computer still sees the NAS on its original card, and it works as usual
	sh("ip -n lan neigh flush dev far; ip netns exec lan ping -c 3 -W 1 10.9.0.3")
	if n := sh("ip -n lan neigh show 10.9.0.3"); !strings.Contains(n, far) {
		t.Error("lan sees", n, "want", far)
	}
	// change the IP
	if ask("10.9.0.51"); Neighbors()[mac.String()] != "10.9.0.51" || strings.Contains(sh("ip route"), "10.9.0.50") {
		t.Error(sh("ip route; ip neigh"))
	}
	// still recognized after the component restarts
	cancel()
	time.Sleep(2 * time.Second)
	ctx2, cancel2 := context.WithCancel(t.Context())
	defer cancel2()
	go Watch(ctx2)
	time.Sleep(2 * time.Second)
	if Neighbors()[mac.String()] != "10.9.0.51" {
		t.Error("forgotten after restart")
	}
	// fixed IP: the NAS answers the VM asking for an address, and the router's answer cannot reach it
	if err := fixed(ctx2, "yvaaaaaaaa", mac.String(), "10.9.0.20"); err == nil {
		t.Error("took the address of another computer")
	}
	if err := fixed(ctx2, "yvaaaaaaaa", mac.String(), "10.9.0.77"); err != nil {
		t.Fatal(err)
	}
	dhcp := func(kind byte, want string) (byte, string) {
		_, _ = f.Write(dhcpFrame(mac, kind, want))
		for end := time.After(2 * time.Second); ; {
			select {
			case b := <-frames:
				if len(b) > 285 && b[12] == 8 && b[13] == 0 && b[23] == 17 && b[37] == 68 {
					return b[284], net.IP(b[58:62]).String()
				}
				continue
			case <-end:
			}
			return 0, ""
		}
	}
	router := func() { // the router answers too, to the broadcast address and to the VM
		done := make(chan error)
		go func() {
			runtime.LockOSThread() // never unlock; the thread ends with the goroutine
			done <- func() error {
				ns, err := os.Open("/run/netns/lan")
				if err != nil {
					return err
				}
				defer ns.Close()
				if err := unix.Setns(int(ns.Fd()), unix.CLONE_NEWNET); err != nil {
					return err
				}
				i, err := net.InterfaceByName("far")
				if err != nil {
					return err
				}
				fd, err := unix.Socket(unix.AF_PACKET, unix.SOCK_RAW, 0)
				if err != nil {
					return err
				}
				defer unix.Close(fd)
				for _, to := range []net.HardwareAddr{{255, 255, 255, 255, 255, 255}, mac} {
					b := append(append(slices.Clone(to), i.HardwareAddr...), 8, 0, 0x45, 0, 0, 36, 0, 0, 0, 0, 64, 17, 0, 0, 10, 9, 0, 1, 255, 255, 255, 255, 0, 67, 0, 68, 0, 16, 0, 0, 1, 2, 3, 4, 5, 6, 7, 8)
					if err := unix.Sendto(fd, b, 0, &unix.SockaddrLinklayer{Ifindex: i.Index}); err != nil {
						return err
					}
				}
				return nil
			}()
		}()
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
	if k, ip := dhcp(discover, ""); k != offer || ip != "10.9.0.77" {
		t.Error("offer", k, ip)
	}
	if k, ip := dhcp(request, "10.9.0.77"); k != ack || ip != "10.9.0.77" {
		t.Error("ack", k, ip)
	}
	if k, _ := dhcp(request, "10.9.0.51"); k != nak {
		t.Error("nak", k)
	}
	heard := func() (n int) {
		for len(frames) > 0 {
			<-frames
		}
		router()
		time.Sleep(300 * time.Millisecond)
		for len(frames) > 0 {
			if b := <-frames; len(b) > 38 && b[12] == 8 && b[13] == 0 && b[23] == 17 && b[37] == 68 {
				n++
			}
		}
		return n
	}
	if n := heard(); n != 0 {
		t.Error("router got through", n)
	}
	if err := fixed(ctx2, "yvaaaaaaaa", mac.String(), ""); err != nil {
		t.Error(err)
	}
	if k, _ := dhcp(discover, ""); k != 0 {
		t.Error("still answering")
	}
	if n := heard(); n != 2 {
		t.Error("router still blocked", n)
	}
	// rebuilt after the NAS changes IP
	sh("ip addr del 10.9.0.3/24 dev eth; ip addr add 10.9.0.4/24 dev eth; ip route replace default via 10.9.0.1")
	time.Sleep(7 * time.Second)
	if a := sh("cat /sys/class/net/" + Link + "/ifalias; ip route"); !strings.Contains(a, "eth 10.9.0.4/24") || strings.Contains(a, "10.9.0.51") {
		t.Error(a)
	}
	// removed after the VM shuts down
	_ = f.Close()
	time.Sleep(7 * time.Second)
	if _, err := os.Stat("/sys/class/net/" + Link); err == nil {
		t.Error("link left behind")
	}
	fmt.Println(sh("ip -br link; ip route"))
}

func dhcpFrame(mac net.HardwareAddr, kind byte, want string) []byte {
	p := make([]byte, 240)
	p[0], p[1], p[2] = 1, 1, 6
	copy(p[28:], mac)
	copy(p[236:], cookie)
	p = append(p, 53, 1, kind)
	if want != "" {
		ip := netip.MustParseAddr(want).As4()
		p = append(append(p, 50, 4), ip[:]...)
	}
	p = append(p, 255)
	n := len(p)
	h := []byte{0x45, 0, byte((n + 28) >> 8), byte(n + 28), 0, 0, 0, 0, 64, 17, 0, 0, 0, 0, 0, 0, 255, 255, 255, 255, 0, 68, 0, 67, byte((n + 8) >> 8), byte(n + 8), 0, 0}
	return bytes.Join([][]byte{{255, 255, 255, 255, 255, 255}, mac, {8, 0}, h, p}, nil)
}

func TestAnswer(t *testing.T) {
	u := uplink{"eth0", netip.MustParsePrefix("192.168.1.3/24"), netip.MustParseAddr("192.168.1.1")}
	mac, _ := net.ParseMAC("52:54:00:00:00:01")
	pins := map[string]netip.Addr{mac.String(): netip.MustParseAddr("192.168.1.50")}
	r := answer(dhcpFrame(mac, discover, ""), pins, u, []netip.Addr{u.gw})
	if len(r) < 342 || !bytes.Equal(r[:6], mac) || r[284] != offer || net.IP(r[58:62]).String() != "192.168.1.50" {
		t.Fatal(r)
	}
	sum := uint32(0)
	for i := 14; i < 34; i += 2 {
		sum += uint32(r[i])<<8 + uint32(r[i+1])
	}
	if sum>>16+sum&0xffff != 0xffff {
		t.Error("checksum")
	}
	if r := answer(dhcpFrame(mac, request, "192.168.1.51"), pins, u, nil); r[284] != nak {
		t.Error("nak")
	}
	if answer(dhcpFrame(mac, discover, ""), nil, u, nil) != nil || answer(make([]byte, 400), pins, u, nil) != nil {
		t.Error("strangers")
	}
	for i := range 300 { // truncated packets
		answer(dhcpFrame(mac, request, "192.168.1.51")[:i%286], pins, u, nil)
	}
}

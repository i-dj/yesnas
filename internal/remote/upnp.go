package remote

import (
	"context"
	"errors"
	"log/slog"
	"net/netip"
	"strings"
	"time"

	"github.com/huin/goupnp"
	"github.com/huin/goupnp/dcps/internetgateway2"
)

// gateway is the router's port-mapping interface; all three versions use the same methods.
type gateway interface {
	GetExternalIPAddressCtx(ctx context.Context) (string, error)
	AddPortMappingCtx(ctx context.Context, host string, port uint16, proto string, inner uint16, client string, on bool, desc string, lease uint32) error
	DeletePortMappingCtx(ctx context.Context, host string, port uint16, proto string) error
	GetServiceClient() *goupnp.ServiceClient
}

const lease = 3600

// findGateway looks for a UPnP-capable router on the LAN.
var findGateway = func(ctx context.Context) (gateway, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	found := make(chan []gateway, 3)
	go func() { l, _, _ := internetgateway2.NewWANIPConnection2ClientsCtx(ctx); found <- asGateways(l) }()
	go func() { l, _, _ := internetgateway2.NewWANIPConnection1ClientsCtx(ctx); found <- asGateways(l) }()
	go func() { l, _, _ := internetgateway2.NewWANPPPConnection1ClientsCtx(ctx); found <- asGateways(l) }()
	var first gateway
	for range 3 {
		for _, g := range <-found {
			if ip, err := g.GetExternalIPAddressCtx(ctx); err == nil && ip != "" && ip != "0.0.0.0" {
				return g, nil // some routers list connections that are not in use
			}
			first = g
		}
	}
	if first == nil {
		return nil, errors.New("No router with UPnP was found. Turn on UPnP in your router.")
	}
	return first, nil
}

func asGateways[T gateway](l []T) (out []gateway) {
	for _, x := range l {
		out = append(out, x)
	}
	return out
}

func openPort(ctx context.Context, g gateway, self string, port int) error {
	add := func(life uint32) error {
		return g.AddPortMappingCtx(ctx, "", uint16(port), "TCP", uint16(port), self, true, "YesNAS", life)
	}
	err := add(lease)
	if err != nil && strings.Contains(err.Error(), "725") { // only permanent mappings are supported
		err = add(0)
	}
	if err == nil {
		return nil
	}
	slog.Warn("upnp", "client", self, "port", port, "err", err)
	switch {
	case strings.Contains(err.Error(), "718"):
		return errors.New("The router has already given this port to another device. Use a different HTTPS port.")
	case strings.Contains(err.Error(), "729"):
		return errors.New("The router itself uses this port. Use a different HTTPS port.")
	case strings.Contains(err.Error(), "606"):
		return errors.New("The router doesn't allow opening ports automatically")
	}
	return errors.New("The router didn't accept the port mapping")
}

var shared = netip.MustParsePrefix("100.64.0.0/10")

// public means the internet can connect directly to this address.
func public(s string) bool {
	ip, err := netip.ParseAddr(s)
	return err == nil && ip.IsGlobalUnicast() && !ip.IsPrivate() && !shared.Contains(ip)
}

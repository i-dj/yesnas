package admin

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

func TestScan(t *testing.T) {
	got := parseScan("BSS 02:00:00:00:00:01(on wlo1)\n\tcapability: ESS Privacy (0x0011)\n\tsignal: -70.00 dBm\n\tSSID: Home 1\n\tRSN:\t * Version: 1\n\t\t * Authentication suites: PSK SAE\n" +
		"BSS 02:00:00:00:00:02(on wlo1) -- associated\n\tcapability: ESS Privacy (0x0011)\n\tsignal: -40.00 dBm\n\tSSID: Home 1\n\tRSN:\t * Version: 1\n\t\t * Authentication suites: PSK\n" +
		"BSS 02:00:00:00:00:03(on wlo1)\n\tcapability: ESS (0x0001)\n\tsignal: -50.00 dBm\n\tSSID: Caf\\xc3\\xa9\n" +
		"BSS 02:00:00:00:00:04(on wlo1)\n\tcapability: ESS Privacy (0x0011)\n\tsignal: -60.00 dBm\n\tSSID: corp\n\t\t * Authentication suites: IEEE 802.1X\n" +
		"BSS 02:00:00:00:00:05(on wlo1)\n\tcapability: ESS Privacy (0x0011)\n\tsignal: -30.00 dBm\n\tSSID: \n")
	if want := []Wifi{{"Home 1", -40, "psk"}, {"Café", -50, "open"}, {"corp", -60, "other"}}; !slices.Equal(got, want) {
		t.Errorf("%+v", got)
	}
}

func TestWifiConfig(t *testing.T) {
	b, err := wifiConfig("wlo1", `Café "x`, `a\b"c123`)
	if err != nil || !strings.Contains(string(b), `access-points: {"Café \"x":{"password":"a\\b\"c123"}}`) {
		t.Error(string(b), err)
	}
	for _, c := range [][2]string{{"", "12345678"}, {"a", "1234567"}, {"a\nb", "12345678"}, {"a", "1234567\n8"}, {strings.Repeat("a", 33), ""}} {
		if _, err := wifiConfig("wlo1", c[0], Secret(c[1])); err == nil {
			t.Error("accepted", c)
		}
	}
	if s := fmt.Sprintf("%+v %v", Request{Pass: "hunter22"}, Request{Pass: "hunter22"}); strings.Contains(s, "hunter22") {
		t.Error(s)
	}
}

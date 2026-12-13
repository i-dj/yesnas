package storage

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Info is information only the root component can read.
type Info struct {
	Disks map[string]*Smart    `json:"disks"` // by kernel name
	Pools map[string]*PoolInfo `json:"pools"` // by storage pool number
	Old   map[string]*Old      `json:"old"`   // drives that can be wiped
}

// Old is content left elsewhere on a drive, such as a RAID member drive taken from another server.
type Old struct {
	What string   `json:"what"`
	With []string `json:"with"` // other drives in the same group
}

// Smart is a drive's health.
type Smart struct {
	Score    int    `json:"score"` // 0–100
	Warn     string `json:"warn"`  // reason it needs attention
	Failed   bool   `json:"failed"`
	Hours    int    `json:"hours"`
	Cycles   int    `json:"cycles"`
	Life     int    `json:"life"`    // NVMe remaining life %
	Written  uint64 `json:"written"` // NVMe total written, bytes
	Realloc  int    `json:"realloc"`
	Firmware string `json:"fw"`
	Iface    string `json:"iface"`
	Testing  *int   `json:"testing"`  // test progress %, empty means no test running
	LastTest int64  `json:"lastTest"` // milliseconds
	Result   string `json:"result"`   // result of the last test: ok failed stopped, empty means never tested
	Full     bool   `json:"full"`     // the last test was a full test
	Attrs    []Attr `json:"attrs"`
}

// Attr is one S.M.A.R.T. metric.
type Attr struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
	Cur  int    `json:"cur"`
	Min  int    `json:"min"`
	Raw  string `json:"raw"`
	Warn bool   `json:"warn"`
}

// PoolInfo is the result of a speed test and data scrub.
type PoolInfo struct {
	Read      float64 `json:"read"` // MB/s, 0 means not tested
	Write     float64 `json:"write"`
	Scrub     int64   `json:"scrub"` // time of the last scrub in milliseconds, 0 means never scrubbed
	ScrubOK   bool    `json:"scrubOk"`
	Scrubbing bool    `json:"scrubbing"`
	Pct       float64 `json:"pct"`
}

func readInfo(ctx context.Context) (out Info) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://helper/info", nil)
	if err != nil {
		return out
	}
	res, err := helper.Do(req)
	if err != nil {
		return out
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusOK {
		_ = json.NewDecoder(res.Body).Decode(&out)
	}
	return out
}

// positions numbers the drive positions: NVMe by PCI address, SATA by the motherboard port it is plugged into, stable across reboots.
func positions(disks []Disk) {
	where := map[string]string{}
	for _, d := range disks {
		where[d.ID], _ = filepath.EvalSymlinks("/sys/block/" + d.ID)
	}
	bayNumbers(disks, where)
}

// ataPort is the kernel's SATA port in a drive's sysfs path, e.g. /ata6/. The kernel numbers the ports of every SATA
// controller in one sequence, in the order the controllers start, so ata6 can be the third port on the board when a
// three-port add-on controller started first. The board's own number is worked out by sataPorts instead.
var ataPort = regexp.MustCompile(`/ata(\d+)/`)

// portPath splits a port's sysfs path into its controller and kernel number.
var portPath = regexp.MustCompile(`^(.*)/ata(\d+)/`)

// ataPorts lists every SATA port in the system, empty ones included, as kernel port number → its controller's sysfs path.
var ataPorts = func() map[int]string {
	out := map[int]string{}
	links, _ := filepath.Glob("/sys/class/ata_port/ata*")
	for _, l := range links {
		real, err := filepath.EvalSymlinks(l)
		if err != nil {
			continue
		}
		if m := portPath.FindStringSubmatch(real + "/"); m != nil {
			n, _ := strconv.Atoi(m[2])
			out[n] = m[1]
		}
	}
	return out
}

// sataPorts maps each kernel port number to the number printed on the board: ports are counted per controller, and
// controllers in PCI address order, so the chipset's own ports (the lowest address) are SATA 1, 2, 3… and an add-on
// card's ports follow. Empty ports keep their number, so an empty first port doesn't shift the others.
func sataPorts(all map[int]string) map[int]int {
	byCtl := map[string][]int{}
	for n, ctl := range all {
		byCtl[ctl] = append(byCtl[ctl], n)
	}
	ctls := make([]string, 0, len(byCtl))
	for c := range byCtl {
		ctls = append(ctls, c)
	}
	slices.Sort(ctls)
	out, next := map[int]int{}, 1
	for _, c := range ctls {
		ns := byCtl[c]
		slices.Sort(ns)
		for _, n := range ns {
			out[n] = next
			next++
		}
	}
	return out
}

// bayNumbers gives each drive its position from its sysfs path (where).
func bayNumbers(disks []Disk, where map[string]string) {
	order := make([]int, len(disks))
	for i := range disks {
		order[i] = i
	}
	slices.SortFunc(order, func(a, b int) int {
		return cmp.Or(strings.Compare(where[disks[a].ID], where[disks[b].ID]), a-b)
	})
	group := func(d Disk) string {
		if d.Kind == "HDD" || d.Kind == "SSD" {
			return "SATA"
		}
		return d.Kind
	}
	// SATA drives on a known port take that port's number first; the rest (SAS cards and the like) count on from the numbers left free
	used := map[string]bool{}
	var board map[int]int
	for _, i := range order {
		if g := group(disks[i]); g == "SATA" {
			if m := ataPort.FindStringSubmatch(where[disks[i].ID]); m != nil {
				if board == nil {
					board = sataPorts(ataPorts())
				}
				n, _ := strconv.Atoi(m[1])
				if b := board[n]; b > 0 {
					n = b
				}
				disks[i].Bay = fmt.Sprintf("%s %d", g, n)
				used[disks[i].Bay] = true
			}
		}
	}
	// the NVMe path contains a boot-order number, so compare only the PCI address before it; different drives have different PCI addresses, so sorting is unaffected
	count := map[string]int{}
	for _, i := range order {
		if disks[i].Bay != "" {
			continue
		}
		g := group(disks[i])
		for {
			count[g]++
			if bay := fmt.Sprintf("%s %d", g, count[g]); !used[bay] {
				disks[i].Bay = bay
				break
			}
		}
	}
}

// link is an NVMe's PCIe link, e.g. PCIe 4.0 ×4.
// lane is the speed of one lane per PCIe generation after encoding overhead, GB/s
var lane = map[string]float64{"2.5": 0.25, "5.0": 0.5, "8.0": 0.985, "16.0": 1.97, "32.0": 3.94, "64.0": 7.56}

// pcieGen is the PCIe generation for each per-lane speed (GT/s).
var pcieGen = map[string]string{"2.5": "1.0", "5.0": "2.0", "8.0": "3.0", "16.0": "4.0", "32.0": "5.0", "64.0": "6.0"}

// linkRate returns the actual speed of the slot (GB/s); when the slot is more than a quarter slower than the drive supports, it also returns the interface the drive supports.
func linkRate(disk string) (float64, string) {
	dir := "/sys/block/" + disk + "/device/device/"
	cur, _, _ := strings.Cut(line(dir+"current_link_speed"), " ")
	most, _, _ := strings.Cut(line(dir+"max_link_speed"), " ")
	w, _ := strconv.Atoi(line(dir + "current_link_width"))
	mw, _ := strconv.Atoi(line(dir + "max_link_width"))
	if lane[cur] == 0 || w == 0 {
		return 0, ""
	}
	rate := lane[cur] * float64(w)
	if full := lane[most] * float64(mw); full > rate*4/3 {
		return rate, fmt.Sprintf("PCIe %s ×%d", pcieGen[most], mw)
	}
	return rate, ""
}

func link(disk string) string {
	dir := "/sys/block/" + disk + "/device/device/"
	speed, _, _ := strings.Cut(line(dir+"current_link_speed"), " ")
	if pcieGen[speed] == "" {
		return ""
	}
	return "PCIe " + pcieGen[speed] + " ×" + line(dir+"current_link_width")
}

package containers

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net"
	"net/http"
	"net/url"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Form is the container config editable on the web page; other config is kept as is on rebuild.
type Form struct {
	Name    string      `json:"name"`
	Image   string      `json:"image"`
	Ports   []FormPort  `json:"ports"`
	Mounts  []FormMount `json:"mounts"`
	Env     []string    `json:"env"` // K=V, excluding those the image ships with
	Restart string      `json:"restart"`
	Memory  uint64      `json:"memory"` // bytes; 0 means unlimited
	Network string      `json:"network"`
	IP      string      `json:"ip"`
	Start   bool        `json:"start"`
}

type FormPort struct {
	Host      uint16 `json:"host"`
	Container uint16 `json:"container"`
	Proto     string `json:"proto"`
	IP        string `json:"ip"` // empty means all addresses
}

type FormMount struct {
	Source string `json:"source"`
	Target string `json:"target"`
	RO     bool   `json:"ro"`
}

type object = map[string]any

// details is the complete container information; Config and HostConfig are kept as is, and only what needs changing is changed on rebuild.
type details struct {
	inspected
	raw struct {
		Config, HostConfig object
		NetworkSettings    struct{ Networks map[string]object }
	}
	image object // config the image ships with
}

var (
	validName   = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{1,62}$`)
	validVolume = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{1,254}$`)
	validRef    = regexp.MustCompile(`^[a-zA-Z0-9][\w.:/@-]{0,254}$`)
	validEnv    = regexp.MustCompile(`^[^=\x00\s]+=[^\x00]*$`)
	restartings = []string{"no", "always", "unless-stopped", "on-failure"}
)

func (f Form) check() error {
	switch {
	case !validName.MatchString(f.Name):
		return errors.New("Container names must be 2–63 characters: letters, digits, - _ .")
	case !validRef.MatchString(f.Image):
		return errors.New("Invalid image name")
	case !slices.Contains(restartings, f.Restart):
		return errors.New("Invalid restart policy")
	case f.Memory > 0 && f.Memory < 64<<20:
		return errors.New("The memory limit must be at least 64 MB")
	case f.Network != "" && !validRef.MatchString(f.Network):
		return errors.New("Invalid network")
	case f.IP != "" && net.ParseIP(f.IP) == nil:
		return errors.New("Invalid IP address")
	}
	for _, p := range f.Ports {
		if p.Container == 0 || p.Proto != "tcp" && p.Proto != "udp" && p.Proto != "sctp" || p.IP != "" && net.ParseIP(p.IP) == nil {
			return errors.New("Invalid port")
		}
	}
	for _, m := range f.Mounts {
		if !strings.HasPrefix(m.Target, "/") || m.Target == "/" || m.Source == "" || strings.Contains(m.Source+m.Target, ":") {
			return errors.New("Invalid mount path: " + m.Source + " → " + m.Target)
		}
		if !strings.HasPrefix(m.Source, "/") && !validVolume.MatchString(m.Source) {
			return errors.New("Volume names can contain only letters, digits, _ . -")
		}
	}
	for _, e := range f.Env {
		if !validEnv.MatchString(e) {
			return errors.New("Invalid environment variable")
		}
	}
	return nil
}

func (d *Docker) inspect(ctx context.Context, id string) (*details, error) {
	var b json.RawMessage
	if err := d.get(ctx, "/containers/"+id+"/json", nil, &b); err != nil {
		return nil, err
	}
	out := &details{}
	if err := json.Unmarshal(b, &out.inspected); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(b, &out.raw); err != nil {
		return nil, err
	}
	var img struct{ Config object }
	// the image may already have been cleaned up; then treat all config as set by the user
	if err := d.get(ctx, "/images/"+out.Image+"/json", nil, &img); err != nil && !errors.Is(err, errNotFound) {
		return nil, err
	}
	out.image = img.Config
	return out, nil
}

func texts(v any) (out []string) {
	l, _ := v.([]any)
	for _, x := range l {
		if s, ok := x.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

func (c *details) form() Form {
	ct := c.container()
	f := Form{Name: ct.Name, Image: ct.Image, Restart: cmp.Or(ct.Restart, "no"), Memory: ct.MemLimit, Start: ct.State != "exited" && ct.State != "created",
		Ports: []FormPort{}, Mounts: []FormMount{}, Env: []string{}, Network: c.network()}
	binds, _ := c.raw.HostConfig["PortBindings"].(object)
	for spec, v := range binds {
		num, proto, _ := strings.Cut(spec, "/")
		l, _ := v.([]any)
		for _, x := range l {
			b, _ := x.(object)
			ip, _ := b["HostIp"].(string)
			if ip == "0.0.0.0" || ip == "::" {
				ip = ""
			}
			host, _ := b["HostPort"].(string)
			if p := (FormPort{port(host), port(num), cmp.Or(proto, "tcp"), ip}); !slices.Contains(f.Ports, p) {
				f.Ports = append(f.Ports, p)
			}
		}
	}
	slices.SortFunc(f.Ports, func(a, b FormPort) int { return cmp.Or(cmp.Compare(a.Host, b.Host), strings.Compare(a.Proto, b.Proto)) })
	for _, m := range ct.Mounts {
		if m.Type == "bind" || m.Type == "volume" {
			f.Mounts = append(f.Mounts, FormMount{m.Source, m.Target, m.RO})
		}
	}
	own := texts(c.image["Env"])
	for _, e := range c.Config.Env {
		if !slices.Contains(own, e) {
			f.Env = append(f.Env, e)
		}
	}
	if n := c.raw.NetworkSettings.Networks[f.Network]; n != nil {
		if ipam, ok := n["IPAMConfig"].(object); ok {
			f.IP, _ = ipam["IPv4Address"].(string)
		}
	}
	return f
}

func (c *details) network() string {
	mode, _ := c.raw.HostConfig["NetworkMode"].(string)
	if mode == "" || mode == "default" {
		return "bridge"
	}
	return mode
}

// spec produces the config used for rebuild: the parts the image ships with are removed, so new defaults take effect after switching to a new image.
func (c *details) spec() object {
	conf, host := maps.Clone(c.raw.Config), maps.Clone(c.raw.HostConfig)
	for _, k := range []string{"User", "WorkingDir", "Volumes", "Healthcheck", "StopSignal", "Shell", "OnBuild", "ExposedPorts"} {
		if reflect.DeepEqual(conf[k], c.image[k]) {
			delete(conf, k)
		}
	}
	// when Entrypoint was set by the user, the image's Cmd no longer takes effect and can't be removed
	if reflect.DeepEqual(texts(conf["Entrypoint"]), texts(c.image["Entrypoint"])) {
		delete(conf, "Entrypoint")
		if reflect.DeepEqual(texts(conf["Cmd"]), texts(c.image["Cmd"])) {
			delete(conf, "Cmd")
		}
	}
	base, _ := c.image["Labels"].(object)
	if labels, ok := conf["Labels"].(object); ok {
		labels = maps.Clone(labels)
		maps.DeleteFunc(labels, func(k string, v any) bool { return base[k] == v })
		conf["Labels"] = labels
	}
	conf["Env"] = c.form().Env
	conf["Image"] = c.Config.Image
	delete(conf, "MacAddress")
	mode := c.network()
	if h, _ := conf["Hostname"].(string); strings.HasPrefix(c.ID, h) || mode == "host" || strings.HasPrefix(mode, "container:") {
		delete(conf, "Hostname")
		delete(conf, "Domainname")
	}
	// when logging uses the default way, follow the current default settings after rebuild
	if l, ok := host["LogConfig"].(object); ok && l["Type"] == "json-file" {
		if opts, _ := l["Config"].(object); len(opts) == 0 {
			delete(host, "LogConfig")
		}
	}

	// unnamed volumes must be kept in use too, otherwise the data would be "lost"
	binds := texts(host["Binds"])
	covered := map[string]bool{}
	for _, b := range binds {
		if p := strings.Split(b, ":"); len(p) > 1 {
			covered[p[1]] = true
		}
	}
	list, _ := host["Mounts"].([]any)
	var keep []any
	for _, x := range list {
		m, _ := x.(object)
		target, _ := m["Target"].(string)
		src, _ := m["Source"].(string)
		if m["Type"] == "volume" && src == "" {
			continue
		}
		covered[target] = true
		keep = append(keep, x)
	}
	for _, m := range c.Mounts {
		if m.Type == "volume" && m.Name != "" && !covered[m.Destination] {
			binds = append(binds, bind(FormMount{m.Name, m.Destination, !m.RW}))
		}
	}
	host["Binds"], host["Mounts"] = binds, keep

	ends := object{}
	for name, n := range c.raw.NetworkSettings.Networks {
		if strings.HasPrefix(mode, "container:") {
			break
		}
		e := object{}
		for _, k := range []string{"IPAMConfig", "Links", "DriverOpts", "GwPriority"} {
			if n[k] != nil {
				e[k] = n[k]
			}
		}
		e["Aliases"] = slices.DeleteFunc(texts(n["Aliases"]), func(a string) bool { return strings.HasPrefix(c.ID, a) })
		ends[name] = e
	}
	conf["HostConfig"], conf["NetworkingConfig"] = host, object{"EndpointsConfig": ends}
	return conf
}

func bind(m FormMount) string {
	if m.RO {
		return m.Source + ":" + m.Target + ":ro"
	}
	return m.Source + ":" + m.Target
}

// apply writes the form into the config; was is the form before the change, and parts that didn't change keep their original form.
func (f Form) apply(conf object, was Form) {
	host := conf["HostConfig"].(object)
	conf["Image"], conf["Env"] = f.Image, f.Env
	if f.Restart != was.Restart {
		host["RestartPolicy"] = object{"Name": f.Restart}
	}
	if f.Memory != was.Memory {
		host["Memory"], host["MemorySwap"], host["MemoryReservation"] = f.Memory, 0, 0
	}
	if !slices.Equal(f.Ports, was.Ports) {
		binds, open := map[string][]object{}, object{}
		if old, ok := conf["ExposedPorts"].(object); ok {
			open = maps.Clone(old)
		}
		for _, p := range f.Ports {
			key := fmt.Sprintf("%d/%s", p.Container, p.Proto)
			host := ""
			if p.Host > 0 {
				host = strconv.Itoa(int(p.Host))
			}
			binds[key], open[key] = append(binds[key], object{"HostIp": p.IP, "HostPort": host}), object{}
		}
		host["PortBindings"], conf["ExposedPorts"] = binds, open
	}
	if !slices.Equal(f.Mounts, was.Mounts) {
		same := func(target string) bool {
			i := slices.IndexFunc(f.Mounts, func(m FormMount) bool { return m.Target == target })
			return i >= 0 && slices.Contains(was.Mounts, f.Mounts[i])
		}
		kept := map[string]bool{}
		var binds []string
		for _, b := range texts2(host["Binds"]) {
			if p := strings.Split(b, ":"); len(p) > 1 && same(p[1]) {
				binds, kept[p[1]] = append(binds, b), true
			}
		}
		var mounts []any
		list, _ := host["Mounts"].([]any)
		for _, x := range list {
			m, _ := x.(object)
			target, _ := m["Target"].(string)
			if m["Type"] != "bind" && m["Type"] != "volume" || same(target) {
				mounts, kept[target] = append(mounts, x), true
			}
		}
		for _, m := range f.Mounts {
			if !kept[m.Target] {
				binds = append(binds, bind(m))
			}
		}
		host["Binds"], host["Mounts"] = binds, mounts
	}
	if f.Network != was.Network || f.IP != was.IP {
		end := object{}
		if f.IP != "" {
			end["IPAMConfig"] = object{"IPv4Address": f.IP}
		}
		host["NetworkMode"], conf["NetworkingConfig"] = f.Network, object{"EndpointsConfig": object{f.Network: end}}
	}
}

func texts2(v any) []string {
	if l, ok := v.([]string); ok {
		return l
	}
	return texts(v)
}

func (d *Docker) create(ctx context.Context, name string, conf object) (string, error) {
	res, err := d.send(ctx, http.MethodPost, "/containers/create", url.Values{"name": {name}}, nil, conf)
	if errors.Is(err, errNotFound) {
		return "", errors.New("This image or network isn't on this NAS. Pull or create it first.")
	}
	if err != nil {
		return "", err
	}
	defer res.Close()
	var out struct{ ID string }
	return out.ID, json.NewDecoder(res).Decode(&out)
}

func (d *Docker) rename(ctx context.Context, id, name string) error {
	return d.call(ctx, http.MethodPost, "/containers/"+id+"/rename", url.Values{"name": {name}}, nil)
}

// remove deletes the container; volumes are always kept.
func (d *Docker) remove(ctx context.Context, id string) error {
	if err := d.Act(ctx, id, "stop"); err != nil && !errors.Is(err, errNotFound) {
		return err
	}
	err := d.call(ctx, http.MethodDelete, "/containers/"+id, url.Values{"force": {"1"}}, nil)
	if errors.Is(err, errNotFound) {
		return nil
	}
	return err
}

// swap replaces the container with a new config: the old one is kept first and deleted only after the new one runs normally; on error with rollback, switch back to the old.
func (d *Docker) swap(ctx context.Context, old *details, name string, conf object, start, rollback bool) error {
	if auto, _ := old.raw.HostConfig["AutoRemove"].(bool); auto {
		return errors.New("This container is deleted automatically when it stops (--rm), so it can't be edited")
	}
	was := strings.TrimPrefix(old.Name, "/")
	if err := d.rename(ctx, old.ID, was+"-yesnas-old"); err != nil {
		return err
	}
	id, err := d.create(ctx, name, conf)
	if err != nil {
		return errors.Join(err, d.rename(ctx, old.ID, was))
	}
	running := old.State.Status == "running" || old.State.Status == "restarting" || old.State.Status == "paused"
	err = d.Act(ctx, old.ID, "stop")
	if err == nil && start {
		if err = d.Act(ctx, id, "start"); err == nil {
			err = d.settled(ctx, id)
		}
	}
	if err == nil || !rollback {
		return errors.Join(err, d.remove(ctx, old.ID))
	}
	back := d.remove(ctx, id)
	if back == nil {
		back = d.rename(ctx, old.ID, was)
	}
	if back == nil && running {
		back = d.Act(ctx, old.ID, "start")
	}
	if back != nil {
		return fmt.Errorf("%w. Switching back to the original container also failed: %w", err, back)
	}
	return fmt.Errorf("%w. Switched back to the original container.", err)
}

// settled waits for the new container to stabilize: no exit within 10 seconds, or up to 2 minutes when there is a health check.
func (d *Docker) settled(ctx context.Context, id string) error {
	for i := 0; ; i++ {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Second):
		}
		var c inspected
		if err := d.get(ctx, "/containers/"+id+"/json", nil, &c); err != nil {
			return err
		}
		health := ""
		if c.State.Health != nil {
			health = c.State.Health.Status
		}
		switch {
		case c.State.Status == "exited" && c.State.ExitCode == 0 && c.HostConfig.RestartPolicy.Name != "always":
			return nil // a one-off task that finished normally
		case c.State.Status != "running" || c.RestartCount > 0:
			return fmt.Errorf("The new container exited after starting (code %d)", c.State.ExitCode)
		case health == "unhealthy":
			return errors.New("The new container failed its health check")
		case i >= 10 && health != "starting", i >= 120:
			return nil
		}
	}
}

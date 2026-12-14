package containers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"

	"yesnas/internal/auth"
)

// The service user is in the docker group, so a container can do anything root can.
// Members (non-admins) with Apps may run containers, but nothing that reaches the host:
// no extra privileges, host namespaces or devices, and only folders they may use themselves.

var (
	errPrivileged = errors.New("Only admins can run containers with privileged access")
	errHostNet    = errors.New("Only admins can run containers on the host network")
	errDevices    = errors.New("Only admins can give a container access to devices")
	errBorrow     = errors.New("Only admins can let a container use another container's mounts or namespaces")
	errBuild      = errors.New("Only admins can build images with extra access")
)

// hostDirs is where no member may mount from, whatever folders they are granted; nor a folder holding one of them.
var hostDirs = []string{"/etc", "/root", "/home", "/proc", "/sys", "/dev", "/boot", "/usr", "/run", "/var/run", "/var/lib/docker", "/var/lib/containerd", "/bin", "/sbin", "/lib", "/lib64", "/snap"}

// harmless system files many apps read
var harmless = []string{"/etc/localtime", "/etc/timezone"}

// limits is what a member may put in a container.
type limits struct {
	own    string                                                               // the app's own folder under the Docker folder; anything inside may be mounted
	deny   []string                                                             // more places like hostDirs: Docker's own folder
	path   func(path string, write bool) error                                  // whether the member may use this folder
	volume func(name string) (driver string, opts map[string]string, err error) // an existing volume; empty driver if there is none
}

// limit is what the caller may put in a container: nil for admins and background tasks, who may use anything.
// own is the app's own folder, if it has one.
func (s *Service) limit(ctx context.Context, own string) (*limits, error) {
	if auth.IsAdmin(ctx) {
		return nil, nil
	}
	var info struct{ DockerRootDir string }
	if err := s.docker.get(ctx, "/info", nil, &info); err != nil {
		return nil, err
	}
	l := &limits{
		path: func(p string, write bool) error { return auth.CheckPath(ctx, p, write) },
		volume: func(name string) (string, map[string]string, error) {
			var v struct {
				Driver  string
				Options map[string]string
			}
			err := s.docker.get(ctx, "/volumes/"+url.PathEscape(name), nil, &v)
			if errors.Is(err, errNotFound) {
				return "", nil, nil
			}
			return v.Driver, v.Options, err
		},
	}
	if info.DockerRootDir != "" {
		l.deny = []string{filepath.Clean(info.DockerRootDir)}
	}
	if own = filepath.Clean(own); validName.MatchString(filepath.Base(own)) && slices.Contains(s.places(), filepath.Dir(own)) {
		l.own = own
	}
	return l, nil
}

// vet refuses a container that only admins may run; name is the container's, whose folder under the Docker folder it may always use.
func (s *Service) vet(ctx context.Context, name string, conf object) error {
	l, err := s.limit(ctx, filepath.Join(s.place(), name))
	if l == nil || err != nil {
		return err
	}
	return l.container(conf)
}

// hits says path is one of the places, inside one, or holds one.
func hits(places []string, path string) bool {
	return slices.ContainsFunc(places, func(d string) bool { return within(d, path) || within(path, d) })
}

// mount checks a host folder or file going into a container.
func (l *limits) mount(src string, write bool) error {
	no := fmt.Errorf("Only admins can mount %s into a container", src)
	if !filepath.IsAbs(src) {
		return no
	}
	p := filepath.Clean(src)
	if !write && slices.Contains(harmless, p) {
		return nil
	}
	real := auth.Resolve(p)
	if st, err := os.Stat(real); p == "/" || real == "/" || strings.HasSuffix(p, ".sock") || err == nil && st.Mode()&os.ModeSocket != 0 {
		return no
	}
	if hits(l.deny, p) || hits(l.deny, real) {
		return no
	}
	if l.own != "" && within(l.own, p) && within(auth.Resolve(l.own), real) {
		return nil
	}
	if hits(hostDirs, p) || hits(hostDirs, real) || l.path(p, write) != nil {
		return no
	}
	return nil
}

// file checks a host file read into a container or an image.
func (l *limits) file(path string) error {
	if !filepath.IsAbs(path) { // a URL, or another image or service
		return nil
	}
	if l.mount(path, false) != nil {
		return fmt.Errorf("Only admins can use %s in a container", path)
	}
	return nil
}

// driver checks a volume's driver and options: a local volume can bind any host folder through its device option.
func (l *limits) driver(name, driver string, opts map[string]string) error {
	if driver != "" && driver != "local" {
		return fmt.Errorf("Only admins can use volume %s", name)
	}
	if d := opts["device"]; strings.HasPrefix(d, "/") {
		return l.mount(d, true)
	}
	return nil
}

// existing checks a named volume that may already exist, perhaps made by an admin with any options.
func (l *limits) existing(name string) error {
	driver, opts, err := l.volume(name)
	if err != nil {
		return err
	}
	return l.driver(name, driver, opts)
}

// confined says the security options only tighten things: no-new-privileges is the one a member may set.
func confined(opts []string) bool {
	for _, o := range opts {
		if o = strings.ReplaceAll(o, "=", ":"); o != "no-new-privileges" && o != "no-new-privileges:true" {
			return false
		}
	}
	return true
}

// shared checks a namespace mode: the host's, or another container's.
func shared(mode string, network bool) error {
	switch {
	case mode == "host" && network:
		return errHostNet
	case mode == "host":
		return errPrivileged
	case strings.HasPrefix(mode, "container:"):
		return errBorrow
	}
	return nil
}

func filled(v any) bool {
	r := reflect.ValueOf(v)
	return r.Kind() == reflect.Slice && r.Len() > 0
}

// container checks a Docker create request.
func (l *limits) container(conf object) error {
	h, _ := conf["HostConfig"].(object)
	on := func(k string) bool { v, _ := h[k].(bool); return v }
	str := func(k string) string { v, _ := h[k].(string); return v }
	switch {
	case on("Privileged") || filled(h["CapAdd"]) || !confined(texts2(h["SecurityOpt"])) || str("CgroupParent") != "":
		return errPrivileged
	case filled(h["Devices"]) || filled(h["DeviceCgroupRules"]):
		return errDevices
	case filled(h["VolumesFrom"]):
		return errBorrow
	}
	for _, k := range []string{"PidMode", "IpcMode", "UTSMode", "UsernsMode", "NetworkMode"} {
		if err := shared(str(k), k == "NetworkMode"); err != nil {
			return err
		}
	}
	for _, b := range texts2(h["Binds"]) {
		p := strings.Split(b, ":")
		ro := len(p) > 2 && slices.Contains(strings.Split(p[2], ","), "ro")
		var err error
		if strings.HasPrefix(p[0], "/") {
			err = l.mount(p[0], !ro)
		} else {
			err = l.existing(p[0])
		}
		if err != nil {
			return err
		}
	}
	list, _ := h["Mounts"].([]any)
	for _, x := range list {
		m, _ := x.(object)
		kind, _ := m["Type"].(string)
		src, _ := m["Source"].(string)
		ro, _ := m["ReadOnly"].(bool)
		var err error
		switch kind {
		case "bind":
			err = l.mount(src, !ro)
		case "volume":
			vo, _ := m["VolumeOptions"].(object)
			dc, _ := vo["DriverConfig"].(object)
			name, _ := dc["Name"].(string)
			opts := map[string]string{}
			if o, ok := dc["Options"].(object); ok {
				for k, v := range o {
					opts[k], _ = v.(string)
				}
			}
			if err = l.driver(src, name, opts); err == nil && src != "" {
				err = l.existing(src)
			}
		case "tmpfs", "image":
		default:
			err = fmt.Errorf("Only admins can mount %s into a container", src)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// many reads a single value or a list.
type many []json.RawMessage

func (m *many) UnmarshalJSON(b []byte) error {
	switch {
	case string(b) == "null":
		*m = nil
	case len(b) > 0 && b[0] == '[':
		return json.Unmarshal(b, (*[]json.RawMessage)(m))
	default:
		*m = many{b}
	}
	return nil
}

// field reads a string, or key of an object.
func field(raw json.RawMessage, key string) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var o map[string]any
	_ = json.Unmarshal(raw, &o)
	s, _ = o[key].(string)
	return s
}

// composeSpec is what is checked in a project, as docker compose config --format=json prints it.
type composeSpec struct {
	Services map[string]struct {
		Privileged   bool     `json:"privileged"`
		CapAdd       []string `json:"cap_add"`
		SecurityOpt  []string `json:"security_opt"`
		Pid          string   `json:"pid"`
		Ipc          string   `json:"ipc"`
		Uts          string   `json:"uts"`
		Userns       string   `json:"userns_mode"`
		Cgroup       string   `json:"cgroup"`
		CgroupParent string   `json:"cgroup_parent"`
		Network      string   `json:"network_mode"`
		Devices      many     `json:"devices"`
		DeviceRules  many     `json:"device_cgroup_rules"`
		VolumesFrom  many     `json:"volumes_from"`
		Volumes      many     `json:"volumes"`
		EnvFile      many     `json:"env_file"`
		LabelFile    many     `json:"label_file"`
		Build        *struct {
			Context      string            `json:"context"`
			Dockerfile   string            `json:"dockerfile"`
			Privileged   bool              `json:"privileged"`
			Entitlements many              `json:"entitlements"`
			Network      string            `json:"network"`
			SSH          many              `json:"ssh"`
			Contexts     map[string]string `json:"additional_contexts"`
		} `json:"build"`
	} `json:"services"`
	Volumes map[string]*struct {
		Name       string            `json:"name"`
		Driver     string            `json:"driver"`
		DriverOpts map[string]string `json:"driver_opts"`
	} `json:"volumes"`
	Configs map[string]*struct {
		File string `json:"file"`
	} `json:"configs"`
	Secrets map[string]*struct {
		File string `json:"file"`
	} `json:"secrets"`
}

// compose checks a project, as docker compose config --format=json prints it.
func (l *limits) compose(b []byte) error {
	var c composeSpec
	if json.Unmarshal(b, &c) != nil {
		return errors.New("Couldn't understand this file")
	}
	for _, name := range slices.Sorted(maps.Keys(c.Services)) {
		v := c.Services[name]
		switch {
		case v.Privileged || len(v.CapAdd) > 0 || !confined(v.SecurityOpt) || v.CgroupParent != "" || v.Cgroup == "host":
			return errPrivileged
		case len(v.Devices) > 0 || len(v.DeviceRules) > 0:
			return errDevices
		case len(v.VolumesFrom) > 0:
			return errBorrow
		}
		for i, mode := range []string{v.Network, v.Pid, v.Ipc, v.Uts, v.Userns} {
			if err := shared(mode, i == 0); err != nil {
				return err
			}
		}
		for _, raw := range v.Volumes {
			if err := l.composeVolume(raw, c); err != nil {
				return err
			}
		}
		for _, raw := range slices.Concat(v.EnvFile, v.LabelFile) {
			if err := l.file(field(raw, "path")); err != nil {
				return err
			}
		}
		if bd := v.Build; bd != nil {
			if bd.Privileged || len(bd.Entitlements) > 0 || bd.Network == "host" || len(bd.SSH) > 0 {
				return errBuild
			}
			for _, f := range append(slices.Collect(maps.Values(bd.Contexts)), bd.Context, bd.Dockerfile) {
				if err := l.file(f); err != nil {
					return err
				}
			}
		}
	}
	for _, name := range slices.Sorted(maps.Keys(c.Volumes)) {
		v := c.Volumes[name]
		if v == nil {
			continue
		}
		if err := l.driver(name, v.Driver, v.DriverOpts); err != nil {
			return err
		}
	}
	for _, f := range slices.Concat(slices.Collect(maps.Values(c.Configs)), slices.Collect(maps.Values(c.Secrets))) {
		if f != nil && f.File != "" {
			if err := l.mount(f.File, false); err != nil {
				return err
			}
		}
	}
	return nil
}

// composeVolume checks one entry under a service's volumes, in long or short syntax.
func (l *limits) composeVolume(raw json.RawMessage, c composeSpec) error {
	var v struct {
		Type     string `json:"type"`
		Source   string `json:"source"`
		ReadOnly bool   `json:"read_only"`
	}
	var short string
	if json.Unmarshal(raw, &short) == nil {
		p := strings.Split(short, ":")
		if len(p) > 1 {
			v.Source = p[0]
		}
		v.ReadOnly = len(p) > 2 && slices.Contains(strings.Split(p[2], ","), "ro")
		v.Type = "volume"
		if strings.HasPrefix(v.Source, "/") || strings.HasPrefix(v.Source, ".") || strings.HasPrefix(v.Source, "~") {
			v.Type = "bind"
		}
	} else if json.Unmarshal(raw, &v) != nil {
		return errors.New("Couldn't understand this file")
	}
	switch v.Type {
	case "bind":
		return l.mount(v.Source, !v.ReadOnly)
	case "volume":
		if v.Source == "" {
			return nil
		}
		name := v.Source
		if top := c.Volumes[v.Source]; top != nil && top.Name != "" {
			name = top.Name
		}
		return l.existing(name)
	case "tmpfs", "image":
		return nil
	}
	return fmt.Errorf("Only admins can mount %s into a container", v.Source)
}

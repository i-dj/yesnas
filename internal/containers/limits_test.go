package containers

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// a member who may use /pool/media; web is the app being deployed
func testLimits() *limits {
	return &limits{
		own:  "/pool/docker/web",
		deny: []string{"/pool/docker/.docker"},
		path: func(p string, write bool) error {
			if within("/pool/media", p) {
				return nil
			}
			return errors.New("no")
		},
		volume: func(name string) (string, map[string]string, error) {
			if name == "evil" {
				return "local", map[string]string{"type": "none", "o": "bind", "device": "/etc"}, nil
			}
			return "", nil, nil
		},
	}
}

func TestComposeLimits(t *testing.T) {
	svc := func(body string) string { return `{"services":{"a":{"image":"alpine",` + body + `}}}` }
	bind := func(src string) string {
		return svc(`"volumes":[{"type":"bind","source":"` + src + `","target":"/x","bind":{}}]`)
	}
	cases := []struct{ name, conf, err string }{
		{"plain", svc(`"ports":[{"target":80,"published":"8080"}]`), ""},
		{"privileged", svc(`"privileged":true`), "privileged"},
		{"cap_add", svc(`"cap_add":["NET_ADMIN"]`), "privileged"},
		{"apparmor", svc(`"security_opt":["apparmor:unconfined"]`), "privileged"},
		{"no-new-privileges", svc(`"security_opt":["no-new-privileges:true"]`), ""},
		{"host pid", svc(`"pid":"host"`), "privileged"},
		{"host ipc", svc(`"ipc":"host"`), "privileged"},
		{"host network", svc(`"network_mode":"host"`), "host network"},
		{"service network", svc(`"network_mode":"service:vpn"`), ""},
		{"devices", svc(`"devices":[{"source":"/dev/dri","target":"/dev/dri","permissions":"rwm"}]`), "devices"},
		{"volumes_from", svc(`"volumes_from":["b"]`), "another container"},
		{"bind root", bind("/"), "mount / into"},
		{"short syntax", svc(`"volumes":["/:/host"]`), "mount / into"},
		{"docker socket", bind("/var/run/docker.sock"), "/var/run/docker.sock"},
		{"other socket", bind("/pool/media/x.sock"), "x.sock"},
		{"etc", bind("/etc"), "/etc"},
		{"parent of system", bind("/var"), "/var"},
		{"pool", bind("/pool/media/films"), ""},
		{"own folder", bind("/pool/docker/web/data"), ""},
		{"not granted", bind("/pool/private"), "/pool/private"},
		{"docker data", bind("/pool/docker/.docker/overlay2"), ".docker"},
		{"localtime", svc(`"volumes":[{"type":"bind","source":"/etc/localtime","target":"/etc/localtime","read_only":true}]`), ""},
		{"localtime rw", bind("/etc/localtime"), "/etc/localtime"},
		{"named volume", `{"services":{"a":{"image":"x","volumes":[{"type":"volume","source":"data","target":"/d","volume":{}}]}},"volumes":{"data":{"name":"p_data"}}}`, ""},
		{"volume bound to etc", `{"services":{"a":{"image":"x"}},"volumes":{"data":{"name":"p_data","driver_opts":{"type":"none","o":"bind","device":"/etc"}}}}`, "/etc"},
		{"existing volume bound to etc", `{"services":{"a":{"image":"x","volumes":[{"type":"volume","source":"v","target":"/d"}]}},"volumes":{"v":{"name":"evil"}}}`, "/etc"},
		{"volume driver", `{"services":{"a":{"image":"x"}},"volumes":{"v":{"driver":"local-persist"}}}`, "volume v"},
		{"secret file", `{"services":{"a":{"image":"x"}},"secrets":{"s":{"file":"/etc/shadow"}}}`, "/etc/shadow"},
		{"env file", svc(`"env_file":[{"path":"/etc/yesnas/yesnas.env"}]`), "yesnas.env"},
		{"own env file", svc(`"env_file":[{"path":"/pool/docker/web/.env"}]`), ""},
		{"privileged build", svc(`"build":{"context":"/pool/media/src","privileged":true}`), "build"},
		{"build from etc", svc(`"build":{"context":"/etc","dockerfile":"Dockerfile"}`), "/etc"},
		{"broken", `{"services":{"a":{"privileged":"yes"}}}`, "understand"},
	}
	for _, c := range cases {
		err := testLimits().compose([]byte(c.conf))
		if c.err == "" && err != nil || c.err != "" && (err == nil || !strings.Contains(err.Error(), c.err)) {
			t.Errorf("%s: %v", c.name, err)
		}
	}
}

func TestContainerLimits(t *testing.T) {
	ok := []object{
		{"Binds": []string{"/pool/media:/media:ro", "data:/data"}, "NetworkMode": "bridge", "IpcMode": "private", "SecurityOpt": nil},
		{"Mounts": []any{object{"Type": "bind", "Source": "/pool/docker/web/cfg", "Target": "/cfg"}, object{"Type": "tmpfs", "Target": "/tmp"}}},
	}
	bad := []object{
		{"Privileged": true},
		{"CapAdd": []any{"SYS_ADMIN"}},
		{"SecurityOpt": []any{"seccomp=unconfined"}},
		{"Binds": []string{"/:/host"}},
		{"Binds": []string{"evil:/x"}},
		{"Mounts": []any{object{"Type": "bind", "Source": "/run/docker.sock", "Target": "/s"}}},
		{"NetworkMode": "host"},
		{"PidMode": "host"},
		{"NetworkMode": "container:abc"},
		{"Devices": []any{object{"PathOnHost": "/dev/sda"}}},
		{"VolumesFrom": []any{"admin-box"}},
	}
	for _, h := range ok {
		if err := testLimits().container(object{"HostConfig": h}); err != nil {
			t.Errorf("%v: %v", h, err)
		}
	}
	for _, h := range bad {
		if err := testLimits().container(object{"HostConfig": h}); err == nil {
			t.Errorf("%v: allowed", h)
		}
	}
}

// A link in the app's own folder doesn't lead out of it.
func TestOwnFolderLink(t *testing.T) {
	own := t.TempDir()
	if err := os.Symlink("/etc", filepath.Join(own, "link")); err != nil {
		t.Fatal(err)
	}
	l := testLimits()
	l.own = own
	if err := l.mount(filepath.Join(own, "data"), true); err != nil {
		t.Fatal(err)
	}
	if err := l.mount(filepath.Join(own, "link"), false); err == nil {
		t.Fatal("followed the link to /etc")
	}
}

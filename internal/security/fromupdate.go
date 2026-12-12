package security

import (
	"bufio"
	"context"
	"crypto/md5"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// fromUpdate is the system package that changed this file, empty if it cannot be told.
// Both must hold: the file (or the file it points to) belongs to a package, and that package was installed within ten minutes before or after the change.
// Belonging to a package is not enough: a config file edited by someone also belongs to a package.
var fromUpdate = func(path string) string {
	st, err := os.Lstat(path)
	if err != nil {
		return ""
	}
	target := path
	if st.Mode()&os.ModeSymlink != 0 {
		if t, err := filepath.EvalSymlinks(path); err == nil {
			target = t
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "dpkg", "-S", target).Output()
	if err != nil {
		return ""
	}
	pkg, _, ok := strings.Cut(strings.TrimSpace(strings.SplitN(string(out), "\n", 2)[0]), ":")
	if !ok || strings.Contains(pkg, ",") {
		return ""
	}
	if !installedNear(pkg, st.ModTime()) {
		return ""
	}
	return pkg
}

// pristine says the file is identical to what the package ships, e.g. a line was added and then removed.
var pristine = func(path string) bool {
	st, err := os.ReadFile("/var/lib/dpkg/status")
	if err != nil {
		return false
	}
	i := strings.Index(string(st), "\n "+path+" ")
	if i < 0 {
		return false
	}
	line, _, _ := strings.Cut(string(st)[i+1:], "\n")
	f := strings.Fields(line)
	b, err := os.ReadFile(path)
	return err == nil && len(f) == 2 && f[1] == fmt.Sprintf("%x", md5.Sum(b))
}

// installedNear checks in the dpkg log whether pkg was installed within ten minutes before or after t.
func installedNear(pkg string, t time.Time) bool {
	f, err := os.Open("/var/log/dpkg.log")
	if err != nil {
		return false
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		x := strings.Fields(sc.Text())
		if len(x) < 5 || x[2] != "status" || x[3] != "installed" || strings.SplitN(x[4], ":", 2)[0] != pkg {
			continue
		}
		at, err := time.ParseInLocation(time.DateTime, x[0]+" "+x[1], time.Local)
		if err == nil && at.Sub(t).Abs() < 10*time.Minute {
			return true
		}
	}
	return false
}

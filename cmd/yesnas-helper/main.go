// Command yesnas-helper runs as root and, only through a local socket, performs storage operations and changes system settings for YesNAS.
package main

import (
	"context"
	"encoding/json"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"yesnas/internal/admin"
	"yesnas/internal/gpu"
	"yesnas/internal/httpx"
	"yesnas/internal/led"
	"yesnas/internal/netfs"
	"yesnas/internal/own"
	"yesnas/internal/pools"
	"yesnas/internal/shares"
	"yesnas/internal/snaps"
	"yesnas/internal/storage"
	"yesnas/internal/update"
	"yesnas/internal/vmhost"
)

func main() {
	// the bundled rclone goes here; Ubuntu's is too old
	_ = os.Setenv("PATH", "/usr/local/lib/yesnas:"+os.Getenv("PATH"))
	// runs once at boot before YesNAS starts (yesnas-boot-update.service), switching to the newest version it can find
	if len(os.Args) > 1 && os.Args[1] == "boot" {
		if err := update.Boot(context.Background(), update.Dir); err != nil {
			slog.Error("boot update", "err", err)
		}
		return
	}
	if err := serve(); err != nil {
		slog.Error("yesnas-helper stopped", "err", err)
		os.Exit(1)
	}
}

func serve() error {
	uid, err := strconv.Atoi(os.Getenv("YESNAS_UID"))
	if err != nil {
		return err
	}
	gid, err := strconv.Atoi(os.Getenv("YESNAS_GID"))
	if err != nil {
		return err
	}
	// only the user running YesNAS can connect; tighten umask first so the socket is never open to others
	syscall.Umask(0o077)
	_ = os.Remove(storage.HelperSocket)
	l, err := net.Listen("unix", storage.HelperSocket)
	if err != nil {
		return err
	}
	if err := os.Chown(storage.HelperSocket, uid, gid); err != nil {
		return err
	}
	syscall.Umask(0o022)

	m := &pools.Manager{UID: uid, GID: gid}
	go m.AdoptMounted()
	files := shares.New(uid, gid)
	history := snaps.New()
	history.Changed = files.Refresh
	remote := netfs.New(uid, gid)
	mux := http.NewServeMux()
	mux.HandleFunc("POST /{action}", func(w http.ResponseWriter, r *http.Request) {
		var req pools.Request
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&req); err != nil {
			httpx.Fail(w, http.StatusBadRequest, "Invalid request")
			return
		}
		// finish even if the caller disconnects; a format must not stop halfway
		ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 10*time.Minute)
		defer cancel()
		action := r.PathValue("action")
		if slices.Contains([]string{"unmount", "eject", "delete", "format"}, action) {
			if err := history.Pause(req.Pool); err != nil {
				httpx.Fail(w, http.StatusConflict, err.Error())
				return
			}
			defer history.Resume(req.Pool)
			files.Pause(ctx, req.Pool)
		}
		done := own.Track()
		out, err := m.Do(ctx, action, req)
		files.Refresh(ctx)
		done()
		slog.Info("storage", "action", action, "pool", req.Pool, "disks", req.Disks, "name", req.Name, "err", err)
		if err != nil {
			httpx.Fail(w, http.StatusConflict, err.Error())
			return
		}
		httpx.JSON(w, out)
	})
	mux.HandleFunc("POST /shares/{action}", func(w http.ResponseWriter, r *http.Request) {
		var req shares.Request
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
			httpx.Fail(w, http.StatusBadRequest, "Invalid request")
			return
		}
		ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), time.Minute)
		defer cancel()
		done := own.Track()
		out, err := files.Do(ctx, r.PathValue("action"), req)
		done()
		if err != nil {
			slog.Warn("shares", "action", r.PathValue("action"), "err", err) // the request contains a password; not logged
			httpx.Fail(w, http.StatusConflict, err.Error())
			return
		}
		httpx.JSON(w, out)
	})
	mux.HandleFunc("POST /snaps/{action}", func(w http.ResponseWriter, r *http.Request) {
		var req snaps.Request
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
			httpx.Fail(w, http.StatusBadRequest, "Invalid request")
			return
		}
		ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 5*time.Minute)
		defer cancel()
		action := r.PathValue("action")
		out, err := history.Do(ctx, action, req)
		if action != "list" && action != "dirs" {
			slog.Info("snapshots", "action", action, "pool", req.Pool, "ids", req.IDs, "kind", req.Kind, "dirs", req.Dirs, "err", err)
		}
		if err != nil {
			httpx.Fail(w, http.StatusConflict, err.Error())
			return
		}
		httpx.JSON(w, out)
	})
	mux.HandleFunc("POST /net/{action}", func(w http.ResponseWriter, r *http.Request) {
		var req netfs.Request
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&req); err != nil {
			httpx.Fail(w, http.StatusBadRequest, "Invalid request")
			return
		}
		ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 3*time.Minute)
		defer cancel()
		action := r.PathValue("action")
		out, err := remote.Do(ctx, action, req)
		if action != "list" { // the request contains a password; not logged
			slog.Info("network storage", "action", action, "name", req.Name, "err", err)
		}
		if err != nil {
			httpx.Fail(w, http.StatusConflict, err.Error())
			return
		}
		httpx.JSON(w, out)
	})
	machines := vmhost.Host{UID: uid, GID: gid}
	mux.HandleFunc("POST /vm/{action}", func(w http.ResponseWriter, r *http.Request) {
		var req vmhost.Request
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&req); err != nil {
			httpx.Fail(w, http.StatusBadRequest, "Invalid request")
			return
		}
		ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), time.Minute)
		defer cancel()
		action := r.PathValue("action")
		out, err := machines.Do(ctx, action, req)
		if action != "check" {
			slog.Info("vm", "action", action, "id", req.ID, "lan", req.LAN, "dev", req.Dev, "err", err)
		}
		if err != nil {
			httpx.Fail(w, http.StatusConflict, err.Error())
			return
		}
		httpx.JSON(w, out)
	})
	sys := admin.New()
	sys.Recover()
	// Docker's data: moving it can take an hour, so it runs in the background and the web side asks for progress
	engine := admin.NewEngineMover("/var/lib/yesnas/docker-move.json")
	engine.Recover(context.Background())
	mux.HandleFunc("POST /docker/{action}", func(w http.ResponseWriter, r *http.Request) {
		switch r.PathValue("action") {
		case "move":
			var req struct{ Root string }
			if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&req); err != nil {
				httpx.Fail(w, http.StatusBadRequest, "Invalid request")
				return
			}
			err := engine.Start(context.WithoutCancel(r.Context()), req.Root)
			slog.Info("docker move", "root", req.Root, "err", err)
			if err != nil {
				httpx.Fail(w, http.StatusConflict, err.Error())
				return
			}
		case "progress":
		default:
			httpx.Fail(w, http.StatusNotFound, "Unknown action")
			return
		}
		httpx.JSON(w, engine.Progress())
	})
	mux.HandleFunc("POST /system/{action}", func(w http.ResponseWriter, r *http.Request) {
		var req admin.Request
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&req); err != nil {
			httpx.Fail(w, http.StatusBadRequest, "Invalid request")
			return
		}
		ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 5*time.Minute)
		defer cancel()
		action := r.PathValue("action")
		if strings.HasPrefix(action, "docker") && engine.Busy() {
			httpx.Fail(w, http.StatusConflict, "Docker's data is being moved. Wait for it to finish.")
			return
		}
		out, err := sys.Do(ctx, action, req)
		if action != "keep" && action != "procs" {
			slog.Info("system", "action", action, "request", req, "err", err)
		}
		if err != nil {
			httpx.Fail(w, http.StatusConflict, err.Error())
			return
		}
		httpx.JSON(w, out)
	})
	// graphics card driver: installing takes minutes, so it runs in the background and the web side asks for progress
	driver := &gpu.Installer{UID: uid}
	mux.HandleFunc("POST /gpu/{action}", func(w http.ResponseWriter, r *http.Request) {
		switch r.PathValue("action") {
		case "install":
			if err := driver.Start(); err != nil {
				httpx.Fail(w, http.StatusConflict, err.Error())
				return
			}
		case "progress":
		default:
			httpx.Fail(w, http.StatusNotFound, "Unknown action")
			return
		}
		httpx.JSON(w, driver.Progress())
	})
	mux.HandleFunc("POST /update", func(w http.ResponseWriter, r *http.Request) {
		var req update.Signed
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 256<<10)).Decode(&req); err != nil {
			httpx.Fail(w, http.StatusBadRequest, "Invalid request")
			return
		}
		if can, why := update.Updatable(); !can {
			httpx.Fail(w, http.StatusConflict, why)
			return
		}
		ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 40*time.Minute)
		defer cancel()
		m, err := update.Install(ctx, req, update.Dir)
		slog.Info("update", "from", update.Build, "to", m.Build, "version", m.Version, "lasting", m.Lasting, "err", err)
		if err != nil {
			httpx.Fail(w, http.StatusConflict, err.Error())
			return
		}
		httpx.JSON(w, map[string]any{"version": m.Version, "lasting": m.Lasting})
		// restart ourselves after replying; the web side exits on its own, and systemd starts both with the new binary
		time.AfterFunc(2*time.Second, func() {
			if err := exec.Command("systemctl", "restart", "yesnas-helper.service").Run(); err != nil {
				slog.Error("restart helper", "err", err)
			}
		})
	})
	mux.HandleFunc("GET /serial", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(admin.Serial())) })
	mux.HandleFunc("GET /features", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(netfs.Features)) })
	mux.HandleFunc("GET /version", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(storage.HelperVersion)) })
	mux.HandleFunc("GET /info", func(w http.ResponseWriter, r *http.Request) {
		info, err := m.Info(r.Context())
		if err != nil {
			httpx.Fail(w, http.StatusInternalServerError, "Couldn't read the drives")
			return
		}
		httpx.JSON(w, info)
	})

	srv := &http.Server{Handler: mux, ReadTimeout: 10 * time.Second}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go m.Tend(ctx)
	go files.Run(ctx)
	go history.Run(ctx)
	go remote.Run(ctx)
	go vmhost.Watch(ctx)
	go led.Steady()
	done := make(chan struct{})
	go func() {
		defer close(done)
		<-ctx.Done()
		_ = srv.Shutdown(context.Background()) // wait for running operations to finish
	}()
	if err := srv.Serve(l); err != http.ErrServerClosed {
		return err
	}
	<-done
	return nil
}

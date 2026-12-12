# YesNAS

NAS admin console: a Go backend, a React web UI and PostgreSQL, compiled into a single executable.

## Layout

```
cmd/yesnas/            entry point
internal/
  app/                 wires up the modules and manages startup and shutdown (the Module interface lives here)
  config/              environment variables
  httpx/               HTTP helpers, static web files
  stream/              live push (SSE)
  postgres/            connection and migrations (migrations/*.sql run automatically at startup)
  host/                local machine info
  metrics/             CPU, memory, network, disk, temperature and history charts
  containers/          Docker containers, images, projects, app installation
  storage/             drives, storage pools, mounted space
  auth/                login and users
  sharing/             shared folders, user groups and permissions
  shares/              root side: generates the Samba and NFS config
  events/              system activity
  files/               file manager, trash, share links, thumbnails, download to the NAS
  library/             albums and media: scans folders, transcodes on demand during playback
  snaps/               Btrfs snapshots: schedules, restore, clone
  netfs/               network mounts: SMB, NFS (kernel), WebDAV, FTP, SFTP, S3 (rclone)
  backup/              scheduled backup to a local storage pool (rsync + hard links)
  remote/              remote access: encrypted tunnel (Tailscale), DDNS, certificates, UPnP
  vm/                  VMs: QEMU running as a normal user, VNC for the web console
  vmhost/              root side: enables KVM and the LAN network adapter for VMs
  terminal/            web terminal
  tasks/               background tasks: Begin for one-off operations, Track for what the system does by itself
web/                   web UI; src/api talks to the backend
design/                the early full UI (demo data), not part of the build; port new features from here
deploy/                database compose file and systemd user service
```

## Adding a module

1. Implement `Routes(mux)` and `Run(ctx)` in `internal/<name>/`, declaring dependencies as small interfaces in the package itself.
2. Add a line to `modules` in `internal/app/app.go`.
3. When state changes, call `Publish(topic, full state)`; the web UI receives it through `TOPICS` in `web/src/api/live.ts`.

## API

| Path | Content |
| --- | --- |
| `GET /api/v1/stream` | Live push: host, metrics, containers, usage, volumes, disks, events, tasks |
| `GET /api/v1/metrics?range=live\|hour\|day` | Resource charts |
| `GET /api/v1/host` · `/containers` · `/volumes` | Current state |
| `GET /api/v1/events?before=<id>&limit=20` | System activity, paged by id |
| `GET /api/v1/docker` | Docker version, images, volumes, networks |
| `GET /api/v1/containers/{id}/logs` | Live logs (SSE) |
| `POST /api/v1/containers/{id}/{start\|stop\|restart}` | Start, stop or restart a container; returns the latest list |
| `POST /api/v1/projects/{name}/{start\|stop\|restart}` | Start, stop or restart a whole Compose project; returns the latest list |
| `POST /api/v1/pools/{action}` | Storage operations, run by the root component; returns the latest drives and storage pools |
| `DELETE /api/v1/tasks` · `/tasks/{id}` | Clear finished task records, delete one record |
| `GET /api/v1/system` · `POST /api/v1/system/{action}` | System settings: name, time, network, SSH, updates, ports, power |
| `GET` · `PUT /api/v1/notify` · `POST /notify/test` | Notification channels and content; secrets are never returned |
| `GET /api/v1/sharing` | Shares, users, user groups and file services; changes go through `/shares` `/groups` `/users` `/services`, all of which return the latest state |
| `GET /api/v1/auth` · `POST /api/v1/auth/{setup\|login\|logout}` | Login |
| `GET /api/v1/remote` · `POST /api/v1/remote/{tunnel\|ddns\|upnp\|cert}` | Remote access; secrets are never returned |
| `GET /healthz` | Health check |

All endpoints except `/api/v1/auth` require login. The admin is created the first time the web UI is opened; if you forget the password, run `make reset-login` to create it again.
Share links `/s/{token}` need no login and expire after 7 days. The terminal and file manager run with the permissions of the account running the service (dj).
For now it is plain HTTP, so passwords are not encrypted on the network; do not expose it directly to the internet.
Write requests coming from other websites are rejected; to access it through a domain name, put the domain in `YESNAS_HOSTS` in `.env` (space-separated).

## Common commands

```
make deploy   # build, start the database, restart the service (generates .env the first time)
make test
make logs
cd web && npm run dev   # for working on the web UI; API requests are forwarded to 8088 automatically
```

## Storage management component

Mounting, formatting and deleting storage pools needs root, so it is done by a separate `yesnas-helper` (code in `cmd/yesnas-helper` and `internal/pools`).
Install or update it after `make deploy`:

    sudo sh deploy/helper.sh

System settings are also changed by it (`internal/admin`). If nobody connects from the web UI within 3 minutes after a network change, the change is reverted automatically.

It only accepts requests on the local socket `/run/yesnas/helper.sock` and re-checks the drives before every operation: it never touches the system drive, drives that have other partitions, or LVM.
Multiple drives are combined into an array with mdadm, optionally with LUKS encryption (keys are in `/etc/yesnas/keys`; back them up in the web UI), with btrfs or ext4 on top.
Storage pools are mounted at `/mnt/<name>`, each backed by a `.mount` unit in `/etc/systemd/system`; fstab is not modified.

Shared folders are written to `/etc/samba/yesnas.conf` and `/etc/exports.d/yesnas.exports`, and `smb.conf` gains only one `include` line (the original file is backed up as `smb.conf.before-yesnas`).
When running a second instance for local testing, point `YESNAS_HELPER` at a different socket, otherwise it will overwrite the real share accounts.

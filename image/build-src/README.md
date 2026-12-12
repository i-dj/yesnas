# YESNAS Ubuntu Live

The [project README](../README.md#build-from-source) covers building and verifying the images.

## Boot media

- Use `dist/yesnas-ubuntu-amd64-usb.img` for x86-64 UEFI USB boot. Writing
  the image overwrites the drive. Disable Secure Boot for the unsigned loader.
- The USB has a FAT32 `YesNAS` volume and an EFI boot partition.
  Edit `config.ini` at the root of `YesNAS`. System persistence uses a
  separate Btrfs disk or pool.
- Use `dist/yesnas-ubuntu-amd64.iso` as optical media for virtual-machine
  trials. Optical media cannot store settings in its copy of `config.ini`.
- YesNAS listens on port 80 and HTTPS on 443. The first visit opens a setup
  wizard: choose to install on an internal drive, or run from memory or the USB
  drive and keep the system on a pool, then create the administrator. The run
  mode is saved in `yesnas.cfg` on the boot volume. Ports and certificates are
  changed in YesNAS.
- With persistence, Docker keeps its data next to the persistence directory
  (for example `.yesnas/system-docker`) and uses the Btrfs driver. Without it, Docker
  uses fuse-overlayfs and containers are gone after a restart.

## Hostname and SSH

Set these fields in `config.ini` before boot when the machine has no screen.
Open the address shown on the startup screen to use YesNAS; the first visit
creates the administrator.

```ini
[system]
hostname = yesnas
[ssh]
enabled = true
port = 2222
username = root
auth = publickey
public_key = ssh-ed25519 REPLACE_WITH_YOUR_PUBLIC_KEY
password =
```

Use `auth = password` with a password of at least 12 characters to enable
SSH password authentication. For a non-root SSH username, YESNAS grants sudo;
a key-only administrator can use sudo without a password when `password` is
blank. SSH cannot use ports 80 or 443. Passwords in `config.ini` are readable
from the FAT partition. After setup, manage SSH in YesNAS instead.

## Network and system storage

Press Enter on the startup screen and choose Network or System storage.

- Network: choose a wired or wireless adapter and DHCP or static IPv4. The
  wizard scans for Wi-Fi, tests the connection and address, and only then
  offers to save. Canceling restores the previous settings. Wi-Fi can also be
  set in `[wifi]`.
- System storage: choose a Btrfs pool and a directory such as `system`, then
  restart. System changes, YesNAS data and Docker data are kept there; the
  first start with a new directory is clean. Create pools in YesNAS. Without a
  pool every restart starts clean. Select `YESNAS USB - Clean boot` to start
  without the pool for recovery.

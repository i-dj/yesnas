# YESNAS

YESNAS is a bootable Ubuntu system for x86-64 UEFI machines. It includes a
local status console, the YesNAS web app behind Caddy, Docker, and Btrfs
system persistence.

## Build from source

Run on an amd64 Linux machine with Docker and the YesNAS source tree (two
levels up by default, or set `YESNAS_SRC`). The build compiles YesNAS, then
installs a clean Ubuntu system with `mmdebstrap` in a disposable container and
packages it with GRUB. It downloads Ubuntu packages and needs network access.

```sh
./build-iso.sh
```

`build-src/packages.txt` lists every package in the image: YesNAS and its
database, Docker, Samba, NFS, FTP, rclone, storage tools and QEMU. Only network
and Wi-Fi firmware is included; graphics firmware and GPU drivers are installed
later from YesNAS when needed. The build writes these files to `dist/`:

| File | Purpose |
| --- | --- |
| `yesnas-ubuntu-amd64-usb.img` | Raw image for an x86-64 UEFI USB drive |
| `yesnas-ubuntu-amd64.iso` | Bootable ISO for virtual machines or optical media |
| `YESNAS-UBUNTU-SHA256SUMS` | SHA-256 checksums for both images |

Verify the outputs from the repository root.

```sh
cd dist
# Linux
sha256sum -c YESNAS-UBUNTU-SHA256SUMS
# macOS
shasum -a 256 -c YESNAS-UBUNTU-SHA256SUMS
```

See the [configuration and operating guide](build-src/README.md) for USB setup,
networking, SSH, storage pools, and system persistence.

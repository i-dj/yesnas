#!/bin/bash
# Called by mmdebstrap after the packages are installed; $1 is the USB system's root. Puts in YesNAS and the boot files, and enables the services.
set -euo pipefail
R=$1
src=/src/build-src
stage=/src/stage
inroot() { chroot "$R" "$@"; }
mounted=; mountpoint -q "$R/proc" || { mount -t proc proc "$R/proc"; mounted=1; }
put() { install -D -m "$1" "$2" "$R$3"; }

# The boot drive's own scripts and services
put 644 "$src/config.ini" /usr/share/usb-web/config.ini
put 755 "$src/configure-network.py" /usr/local/libexec/usb-configure-network
put 755 "$src/ethernet-follow.py" /usr/local/libexec/yesnas-ethernet
put 755 "$src/start-wifi" /usr/local/libexec/yesnas-start-wifi
put 755 "$src/console-status.py" /usr/local/libexec/yesnas-console-status
put 755 "$src/console-font.sh" /usr/local/libexec/yesnas-console-font
put 644 "$src/yesnas-config.py" /usr/local/libexec/yesnas_config.py
put 644 "$src/network-wizard.py" /usr/local/libexec/yesnas_network_wizard.py
put 755 "$src/configure-ssh.py" /usr/local/libexec/yesnas_configure_ssh.py
put 644 "$src/pool-manager.py" /usr/local/libexec/yesnas_pool_manager.py
put 755 "$src/pool-manager.py" /usr/local/libexec/yesnas-persist
put 755 "$src/usb-medium.sh" /usr/local/libexec/yesnas-usb
put 644 "$src/yesnas-metrics.py" /usr/local/libexec/yesnas_metrics.py
put 755 "$src/system-settings.py" /usr/local/libexec/yesnas-system-settings
put 755 "$src/docker-storage.sh" /usr/local/libexec/yesnas-docker-storage
put 755 "$src/account.sh" /usr/local/libexec/yesnas-account
put 755 "$src/database.sh" /usr/local/libexec/yesnas-database
put 644 "$src/early-storage.sh" /usr/share/yesnas/early-storage.sh
put 755 "$src/yesnas-initramfs-hook" /etc/initramfs-tools/hooks/yesnas-storage
put 755 "$src/wait-medium" /etc/initramfs-tools/scripts/init-premount/yesnas-medium
for unit in usb-network yesnas-wifi yesnas-console yesnas-ssh yesnas-system \
    yesnas-docker-storage yesnas-account yesnas-database yesnas-helper yesnas-usb yesnas-boot-update yesnas-ethernet; do
    put 644 "$src/$unit.service" "/etc/systemd/system/$unit.service"
done

# YesNAS: the web service runs as the uid 1000 account (a user service, as on a server); the storage helper runs as root.
# The account starts as yesnas and is renamed at boot to config.ini's username (yesnas-account)
put 755 "$stage/yesnas" /usr/local/lib/yesnas/yesnas
put 755 "$stage/yesnas-helper" /usr/local/lib/yesnas/yesnas-helper
put 755 "$stage/rclone" /usr/local/lib/yesnas/rclone # not Ubuntu's: 1.60 hangs reading SFTP
ln -s ../lib/yesnas/rclone "$R/usr/local/bin/rclone"
put 755 "$stage/uv" /usr/local/lib/yesnas/uv # installs the recognition service's libraries
cp -a "$stage/python" "$R/usr/local/lib/yesnas/python" # the recognition service's Python
chown -R root:root "$R/usr/local/lib/yesnas/python"
put 755 "$stage/ffmpeg" /usr/local/bin/ffmpeg # small build for thumbnails, see build-ffmpeg.sh
put 755 "$stage/ffprobe" /usr/local/bin/ffprobe
# not used: 32-bit machine emulator (virtual machines are 64-bit) and containerd's debugging tools (Docker doesn't need them)
rm -f "$R/usr/bin/qemu-system-i386" "$R/usr/bin/ctr" "$R/usr/bin/containerd-stress"
inroot useradd -m -u 1000 -U -s /bin/bash -c YesNAS yesnas
inroot usermod -aG docker,kvm yesnas
# The web page uses 80 and 443 directly, with no reverse proxy; a normal account must be able to use ports below 1024
printf 'net.ipv4.ip_unprivileged_port_start = 80\n' >"$R/etc/sysctl.d/60-yesnas-web.conf"
# The database role has the account's name, so it isn't in the connection string
printf 'DATABASE_URL="postgres:///yesnas?host=/var/run/postgresql&sslmode=disable"\nYESNAS_ADDR=:80\nYESNAS_HTTPS=443\n' \
    | install -D -m 600 -o 1000 -g 1000 /dev/stdin "$R/etc/yesnas/web.env"
user_units="$R/home/yesnas/.config/systemd/user"
install -D -m 644 "$src/yesnas-web.service" "$user_units/yesnas-web.service"
mkdir -p "$user_units/default.target.wants"
ln -sfn ../yesnas-web.service "$user_units/default.target.wants/yesnas-web.service"
chown -R 1000:1000 "$R/home/yesnas/.config"
mkdir -p "$R/var/lib/systemd/linger" && : >"$R/var/lib/systemd/linger/yesnas"

# At boot, mount the boot drive folder into the pool, before 9990-overlay.sh picks the write layer
python3 - "$R/usr/lib/live/boot/9990-overlay.sh" <<'PATCH'
import sys
from pathlib import Path
source = Path(sys.argv[1])
code = source.read_text()
marker = '\tif [ -z "${cowdevice}" ]'
hook = "\t. /scripts/yesnas/early-storage\n\n"
if code.count(marker) != 1:
    raise SystemExit("Unexpected live-boot overlay layout")
if hook not in code:
    source.write_text(code.replace(marker, hook + marker))
PATCH
inroot update-initramfs -u

# Services: SSH is off by default and turned on by config.ini or YesNAS
inroot systemctl disable ssh.service ssh.socket 2>/dev/null || true
mkdir -p "$R/etc/systemd/system-generators"
ln -sfn /dev/null "$R/etc/systemd/system-generators/systemd-ssh-generator"
rm -f "$R"/etc/ssh/ssh_host_*_key "$R"/etc/ssh/ssh_host_*_key.pub
inroot systemctl mask getty@tty1.service
inroot systemctl disable console-setup.service wpa_supplicant.service 2>/dev/null || true
# Enabling systemd-networkd also enables waiting for the network, which by default waits up to 2 minutes
# for every port, cables or not; Docker and so YesNAS start after it. One port with an address is enough.
mkdir -p "$R/etc/systemd/system/systemd-networkd-wait-online.service.d"
printf '[Service]\nExecStart=\nExecStart=/usr/lib/systemd/systemd-networkd-wait-online --any --timeout=20\n' \
    >"$R/etc/systemd/system/systemd-networkd-wait-online.service.d/yesnas.conf"
# Startup progress is on the console screen; systemd's own lines would print over it
mkdir -p "$R/etc/systemd/system.conf.d"
printf '[Manager]\nShowStatus=error\n' >"$R/etc/systemd/system.conf.d/yesnas.conf"
inroot systemctl enable usb-network.service yesnas-wifi.service yesnas-console.service yesnas-ssh.service \
    yesnas-system.service yesnas-docker-storage.service \
    yesnas-account.service yesnas-database.service yesnas-helper.service yesnas-usb.service yesnas-boot-update.service yesnas-ethernet.service \
    docker.service postgresql.service \
    chrony.service smartmontools.service systemd-networkd.service systemd-resolved.service

# Updates are on by default: check daily, install security patches and regular updates; never restart on its own.
# The same files YesNAS writes when the switches in System update change.
printf 'APT::Periodic::Update-Package-Lists "1";\nAPT::Periodic::Unattended-Upgrade "1";\n' >"$R/etc/apt/apt.conf.d/20auto-upgrades"
printf '// Written by YesNAS: also install regular updates automatically\nUnattended-Upgrade::Allowed-Origins { "${distro_id}:${distro_codename}-updates"; };\n' \
    >"$R/etc/apt/apt.conf.d/51yesnas-all-updates"

# Each machine makes its own at first boot
: >"$R/etc/machine-id"
mkdir -p "$R/var/lib/dbus" && ln -sfn /etc/machine-id "$R/var/lib/dbus/machine-id"
ln -sfn /run/systemd/resolve/stub-resolv.conf "$R/etc/resolv.conf"
printf 'yesnas\n' >"$R/etc/hostname"
printf '127.0.0.1 localhost\n127.0.1.1 yesnas\n::1 localhost ip6-localhost ip6-loopback\n' >"$R/etc/hosts"
date -u +'%Y-%m-%d %H:%M UTC' >"$R/usr/share/usb-web/build-date"
rm -rf "$R"/var/lib/apt/lists/* "$R"/var/cache/apt/*.bin "$R"/var/cache/apt/archives/*.deb
[ -z "$mounted" ] || umount "$R/proc"

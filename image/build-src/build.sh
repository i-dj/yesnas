#!/bin/bash
# Runs in a throwaway Ubuntu amd64 container (see ../build-iso.sh).
# The build tools are in the container; mmdebstrap installs the USB system in /work/rootfs with only the packages in packages.txt.
set -euo pipefail
if [ "${YESNAS_BUILD_CONTAINER:-0}" != 1 ] || [ "$(dpkg --print-architecture)" != amd64 ] ||
    ! grep -q '^ID=ubuntu$' /etc/os-release; then
    echo "Run this script inside a disposable Ubuntu linux/amd64 container." >&2
    exit 1
fi
[ -x /src/stage/yesnas ] && [ -x /src/stage/yesnas-helper ] || {
    echo "YesNAS binaries are missing in stage/. Run ../build-iso.sh instead." >&2
    exit 1
}
src=/src/build-src
bash "$src/install-ubuntu.sh"

. /etc/os-release
mirror=http://archive.ubuntu.com/ubuntu
parts="main restricted universe"
packages=$(sed 's/#.*//' "$src/packages.txt" | tr -s ' \n' ',' | sed 's/^,//; s/,$//')
rm -rf /work && mkdir -p /work/release/live /work/release/boot/grub /src/dist
# no documentation, manuals or translations on a NAS; license files stay
nodocs=(--dpkgopt='path-exclude=/usr/share/doc/*' --dpkgopt='path-include=/usr/share/doc/*/copyright'
    --dpkgopt='path-exclude=/usr/share/man/*' --dpkgopt='path-exclude=/usr/share/info/*'
    --dpkgopt='path-exclude=/usr/share/locale/*' --dpkgopt='path-include=/usr/share/locale/locale.alias'
    --dpkgopt='path-exclude=/usr/share/lintian/*' --dpkgopt='path-exclude=/usr/share/linda/*')
mmdebstrap --variant=apt --components="${parts// /,}" --include="$packages" "${nodocs[@]}" \
    --customize-hook="bash $src/customize.sh \"\$1\"" \
    "$VERSION_CODENAME" /work/rootfs \
    "deb $mirror $VERSION_CODENAME $parts" \
    "deb $mirror $VERSION_CODENAME-updates $parts" \
    "deb http://security.ubuntu.com/ubuntu $VERSION_CODENAME-security $parts"

cp -L /work/rootfs/boot/vmlinuz /work/release/live/vmlinuz
cp -L /work/rootfs/boot/initrd.img /work/release/live/initrd.img
cp "$src/config.ini" /work/release/
cat >/work/release/boot/grub/grub.cfg <<'GRUB'
set timeout=2
menuentry 'YesNAS' {
    search --no-floppy --file --set=root /live/filesystem.squashfs
    linux /live/vmlinuz boot=live loglevel=3 systemd.show_status=auto fbcon=font:TER16x32 console=ttyS0,115200n8 console=tty0
    initrd /live/initrd.img
}
GRUB
mksquashfs /work/rootfs /work/release/live/filesystem.squashfs -noappend -comp zstd \
    -wildcards -e 'boot/*' 'tmp/*' 'run/*' 'var/tmp/*' 'proc/*' 'sys/*' 'dev/*'
grub-mkrescue -o /src/dist/yesnas-ubuntu-amd64.iso /work/release
bash "$src/make-usb.sh"
cd /src/dist
sha256sum yesnas-ubuntu-amd64.iso yesnas-ubuntu-amd64-usb.img > YESNAS-UBUNTU-SHA256SUMS

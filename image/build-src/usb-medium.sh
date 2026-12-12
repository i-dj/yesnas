#!/bin/sh
# With toram, live-boot copies the whole USB stick into memory and unmounts it, so /run/live/medium is a read-only copy in memory.
# This mounts the stick's data partition again at /run/live/usb (read-only, made writable briefly to write config.ini).
set -u
error=/run/yesnas-boot/usb-error
mkdir -p -m 700 /run/yesnas-boot
rm -f "$error"
[ "$(findmnt -no FSTYPE --mountpoint /run/live/medium)" = vfat ] && exit 0
mountpoint -q /run/live/usb && exit 0
mkdir -p /run/live/usb
for dev in $(lsblk -nrpo NAME,FSTYPE | awk '$2 == "vfat" { print $1 }'); do
    mount -o ro,noatime "$dev" /run/live/usb 2>/dev/null || continue
    # with two YesNAS USB sticks in one machine, use the one whose contents match this boot
    if [ -f /run/live/usb/live/filesystem.squashfs ] &&
        cmp -s /run/live/usb/config.ini /run/live/medium/config.ini; then
        exit 0
    fi
    umount /run/live/usb
done
echo "Boot USB not found. Settings cannot be saved until it is plugged in and YesNAS restarts." >"$error"

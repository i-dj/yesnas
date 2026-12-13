#!/bin/bash
set -euo pipefail
cd /work
mkdir -p usb-files
xorriso -osirrox on -indev /src/dist/yesnas-ubuntu-amd64.iso -extract /live usb-files/live
cp /src/build-src/config.ini usb-files/
for file in vmlinuz initrd.img; do
    if [ -L "usb-files/live/$file" ]; then
        target=$(readlink -f "usb-files/live/$file")
        mv -f "$target" "usb-files/live/$file"
    elif [ ! -f "usb-files/live/$file" ]; then
        versions=("usb-files/live/$file"-*)
        [ "${#versions[@]}" -eq 1 ]
        mv "${versions[0]}" "usb-files/live/$file"
    fi
done
find usb-files/live -type l -delete
cat > grub-usb.cfg <<'GRUB'
insmod part_msdos
insmod part_gpt
insmod fat
insmod regexp
set timeout=4
set default=0
# Start the system on the drive holding this boot file, not on another drive with YesNAS on it (a USB stick left in, an older install).
# GRUB isn't always told which drive it started from, so the ID of the drive's system partition is written in place of the mark
# below: in make-usb.sh for the USB stick, and when installing to a drive (internal/pools/medium.go). Keep the mark's length.
set mine=@@YESNAS-MEDIUM@@
set root=
if regexp '^[0-9A-F]{4}-[0-9A-F]{4}$' "$mine"; then search --no-floppy --fs-uuid --set=root "$mine"; fi
if [ -z "$root" ]; then
    regexp --set=1:disk '^\(?(hd[0-9]+)' "$cmdpath"
    search --no-floppy --file --set=root --hint="$disk," /live/filesystem.squashfs
fi
# Tell the system which drive it is, so another drive with YesNAS on it is not mixed up
probe --set=medium --fs-uuid $root
# How it runs (from memory or from the drive) is chosen in the first YesNAS setup
if [ -f /yesnas.cfg ]; then source /yesnas.cfg; fi
# By default the whole system is read into memory: the stick isn't read after boot and a loose stick doesn't matter; with too little memory live-boot runs from the stick
menuentry 'YesNAS' {
    linux /live/vmlinuz boot=live live-media=/dev/disk/by-uuid/$medium toram noeject loglevel=3 systemd.show_status=auto fbcon=font:TER16x32 console=ttyS0,115200n8 console=tty0
    initrd /live/initrd.img
}
menuentry 'YesNAS - Run from drive' {
    linux /live/vmlinuz boot=live live-media=/dev/disk/by-uuid/$medium noeject loglevel=3 systemd.show_status=auto fbcon=font:TER16x32 console=ttyS0,115200n8 console=tty0
    initrd /live/initrd.img
}
menuentry 'YesNAS - Clean boot' {
    linux /live/vmlinuz boot=live live-media=/dev/disk/by-uuid/$medium nopersistence noeject loglevel=3 systemd.show_status=auto fbcon=font:TER16x32 console=ttyS0,115200n8 console=tty0
    initrd /live/initrd.img
}
GRUB
grub-mkstandalone -O x86_64-efi -o BOOTX64.EFI "boot/grub/grub.cfg=grub-usb.cfg"

# A FAT32 data partition is exposed to users, with a separate EFI system partition.
# Allocate both filesystems independently so they cannot extend over partition boundaries.
# also used when installing to an internal drive
cp BOOTX64.EFI usb-files/live/
# 160M extra: an online update keeps its package here for the next boot (see yesnas-boot-update.service)
data_mb=$(( $(du -sm usb-files | cut -f1) + 160 ))
esp_mb=40
truncate -s "${data_mb}M" data.fat
truncate -s "${esp_mb}M" esp.fat
volid=$(od -An -N4 -tx4 /dev/urandom | tr -d ' ' | tr a-f A-F)
mkfs.fat -F 32 -n YesNAS-USB -i "$volid" data.fat
mkfs.fat -F 32 -n EFI esp.fat
mcopy -i data.fat -s usb-files/config.ini usb-files/live ::
mmd -i esp.fat ::/EFI ::/EFI/BOOT
# the stick's own boot file starts the system on the stick; the copy in live/ keeps the mark for installs
python3 - BOOTX64.EFI usb-boot.efi "${volid:0:4}-${volid:4:4}" <<'PY'
import sys
src, dst, medium = sys.argv[1:]
mark = b"@@YESNAS-MEDIUM@@"
data = open(src, "rb").read()
assert data.count(mark) == 1, "the boot settings must hold the mark once, uncompressed"
open(dst, "wb").write(data.replace(mark, medium.encode().ljust(len(mark))))
PY
mcopy -i esp.fat usb-boot.efi ::/EFI/BOOT/BOOTX64.EFI

image=/src/dist/yesnas-ubuntu-amd64-usb.img
python3 - "$image" "$data_mb" "$esp_mb" <<'PY'
import struct
import sys

image, data_mb, esp_mb = sys.argv[1:]
data_start = 2048
data_size = int(data_mb) * 2048
esp_start = data_start + data_size
esp_size = int(esp_mb) * 2048
mbr = bytearray(512)
for index, (kind, start, size) in enumerate(((0x0c, data_start, data_size), (0xef, esp_start, esp_size))):
    struct.pack_into("<B3sB3sII", mbr, 446 + 16 * index, 0, b"\xfe\xff\xff", kind, b"\xfe\xff\xff", start, size)
mbr[510:] = b"\x55\xaa"
with open(image, "wb") as output:
    output.write(mbr)
    output.truncate((esp_start + esp_size) * 512)
PY
dd if=data.fat of="$image" bs=1M seek=1 conv=notrunc status=none
dd if=esp.fat of="$image" bs=1M seek=$((1 + data_mb)) conv=notrunc status=none

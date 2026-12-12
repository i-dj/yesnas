#!/bin/bash
# Build the USB stick image: compile YesNAS, then install the system and pack it in a throwaway container.
# Usage: ./build-iso.sh            The YesNAS code is one level up by default; set YESNAS_SRC to use another
# Output in dist/: yesnas-ubuntu-amd64-usb.img (for a USB stick) and yesnas-ubuntu-amd64.iso (for virtual machines)
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
yesnas=${YESNAS_SRC:-$(cd "$here/.." && pwd)}
[ -f "$yesnas/cmd/yesnas/main.go" ] || { echo "YesNAS code not found in $yesnas (set YESNAS_SRC)" >&2; exit 1; }
make -C "$yesnas" build
[ -x "$yesnas/bin/rclone" ] || { echo "$yesnas/bin/rclone is missing; download it from https://rclone.org/downloads/" >&2; exit 1; }
# A small ffmpeg for thumbnails instead of Ubuntu's, which pulls in about 160 packages; built once and kept in cache/
ffmpeg_version=8.0.1
ffmpeg_dir="$here/cache/ffmpeg-$ffmpeg_version"
if [ ! -x "$ffmpeg_dir/ffmpeg" ] || [ ! -x "$ffmpeg_dir/ffprobe" ]; then
    mkdir -p "$here/cache"
    docker run --rm --platform linux/amd64 -e FFMPEG_VERSION="$ffmpeg_version" \
        -v "$here:/src" ubuntu:26.04 bash /src/build-src/build-ffmpeg.sh
fi
rm -rf "$here/stage" && mkdir -p "$here/stage"
install -m 755 "$yesnas/bin/yesnas" "$yesnas/bin/yesnas-helper" "$yesnas/bin/rclone" \
    "$ffmpeg_dir/ffmpeg" "$ffmpeg_dir/ffprobe" "$here/stage/"
docker run --rm --platform linux/amd64 --privileged \
    -e YESNAS_BUILD_CONTAINER=1 \
    -v "$here:/src" \
    ubuntu:26.04 bash /src/build-src/build.sh
rm -rf "$here/stage"

# rclone isn't updated automatically: a new version must be tested for reads, writes and hangs first. This only says so
have=$("$yesnas/bin/rclone" version | sed -n '1s/^rclone //p')
new=$(curl -fsS -m 10 https://downloads.rclone.org/version.txt | sed 's/^rclone //') || new=
if [ -z "$new" ]; then
    echo "rclone $have; could not check for a newer version"
elif [ "$new" = "$have" ]; then
    echo "rclone $have is the newest"
else
    echo "rclone $new is out (have $have); test it before putting it in bin/rclone"
fi

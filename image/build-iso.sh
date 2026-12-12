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
# Python and uv for the recognition service, so turning it on only downloads its libraries and models.
# Python 3.13 rather than Ubuntu's 3.14: OpenVINO (Intel graphics) has no build for 3.14 yet
python_build=20261211 python_version=3.13.18 uv_version=0.13.15
python_tar=cpython-$python_version+$python_build-x86_64-unknown-linux-gnu-install_only_stripped.tar.gz
fetch() { # fetch <file> <url> <sha256>: download into cache/ once, check it every time
    [ -s "$here/cache/$1" ] || { curl -fL --retry 3 -o "$here/cache/$1.part" "$2" && mv "$here/cache/$1.part" "$here/cache/$1"; }
    echo "$3  $here/cache/$1" | sha256sum -c --quiet || { rm -f "$here/cache/$1"; echo "$1: wrong checksum" >&2; exit 1; }
}
mkdir -p "$here/cache"
fetch "$python_tar" "https://github.com/astral-sh/python-build-standalone/releases/download/$python_build/$python_tar" \
    611aa9224aa2888f72cb561e68938a16fd6fdfef92a2bbdaee439adf54b61dca
fetch "uv-$uv_version.tar.gz" "https://github.com/astral-sh/uv/releases/download/$uv_version/uv-x86_64-unknown-linux-gnu.tar.gz" \
    0bfe1e1319fcf977189b2cae1e39de6525f9412714a580b5c6d209d03e7dceab

rm -rf "$here/stage" && mkdir -p "$here/stage"
install -m 755 "$yesnas/bin/yesnas" "$yesnas/bin/yesnas-helper" "$yesnas/bin/rclone" \
    "$ffmpeg_dir/ffmpeg" "$ffmpeg_dir/ffprobe" "$here/stage/"
tar -xzf "$here/cache/uv-$uv_version.tar.gz" -C "$here/stage" --strip-components=1 uv-x86_64-unknown-linux-gnu/uv
tar -xzf "$here/cache/$python_tar" -C "$here/stage"
# leave out what a service doesn't use: Tk, IDLE, pip (uv installs), headers, docs
(cd "$here/stage/python" && rm -rf bin/idle* bin/pip* bin/pydoc* lib/itcl* lib/libtcl* lib/tcl* lib/tk* lib/thread* \
    lib/pkgconfig include share lib/python3.13/{idlelib,tkinter,turtledemo,turtle.py,ensurepip,pydoc_data} \
    lib/python3.13/site-packages/pip* lib/python3.13/lib-dynload/_tkinter* &&
    ln -sf libpython3.13.so.1.0 lib/libpython3.13.so)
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

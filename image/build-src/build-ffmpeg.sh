#!/bin/bash
# Runs in a disposable Ubuntu container (see ../build-iso.sh): builds a small ffmpeg and ffprobe for thumbnails.
# Ubuntu's ffmpeg pulls in about 160 packages (LLVM, Mesa, many encoders, speech synthesis); YesNAS only decodes
# common pictures and videos, scales, stitches HEIC tiles and writes JPEG.
# Output: /src/cache/ffmpeg-$VER/{ffmpeg,ffprobe}, linked to Ubuntu's zlib and dav1d (AVIF and AV1).
set -euo pipefail
VER=${FFMPEG_VERSION:?}
out=/src/cache/ffmpeg-$VER
export DEBIAN_FRONTEND=noninteractive
apt-get update
apt-get install -y --no-install-recommends build-essential nasm pkg-config zlib1g-dev libdav1d-dev xz-utils curl ca-certificates
tarball=/src/cache/ffmpeg-$VER.tar.xz
[ -s "$tarball" ] || curl -fL --retry 3 -o "$tarball" "https://ffmpeg.org/releases/ffmpeg-$VER.tar.xz"
work=$(mktemp -d)
tar -xJf "$tarball" -C "$work"
cd "$work/ffmpeg-$VER"
list() { local IFS=,; echo "$*"; }
./configure \
    --prefix=/usr/local --disable-debug --disable-doc --disable-autodetect --disable-everything \
    --disable-network --disable-ffplay --disable-avdevice --disable-swresample --enable-ffmpeg --enable-ffprobe \
    --enable-zlib --enable-libdav1d \
    --enable-protocol="$(list file pipe)" \
    --enable-demuxer="$(list image2 mov matroska avi mpegts mpegps flv asf ogg gif rm h264 hevc \
        jpeg_pipe png_pipe webp_pipe gif_pipe bmp_pipe tiff_pipe)" \
    --enable-decoder="$(list mjpeg png apng gif webp bmp tiff h264 hevc vp8 vp9 libdav1d mpeg4 mpeg1video mpeg2video \
        msmpeg4v1 msmpeg4v2 msmpeg4v3 wmv1 wmv2 wmv3 vc1 h263 theora prores dnxhd rv30 rv40 flv)" \
    --enable-parser="$(list h264 hevc mjpeg png gif webp bmp vp8 vp9 av1 mpeg4video mpegvideo vc1 h263 dnxhd)" \
    --enable-bsf="$(list h264_mp4toannexb hevc_mp4toannexb vp9_superframe_split)" \
    --enable-encoder=mjpeg --enable-muxer="$(list mjpeg image2)" \
    --enable-filter="$(list scale xstack crop transpose hflip vflip format null)"
make -j"$(nproc)"
mkdir -p "$out"
install -m 755 -s ffmpeg ffprobe "$out/"
"$out/ffmpeg" -hide_banner -version | head -1

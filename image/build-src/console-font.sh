#!/bin/sh
set -eu
# Keep enough cells for the status screen on smaller framebuffers.
size=${1:-0,0}
width=${size%,*}
height=${size#*,}
if [ "$width" -ge 1120 ] && [ "$height" -ge 768 ]; then
    font=24x12
    cell_width=12
    cell_height=24
elif [ "$width" -ge 800 ] && [ "$height" -ge 560 ]; then
    font=20x10
    cell_width=10
    cell_height=20
else
    font=16
    cell_width=8
    cell_height=16
fi
expected="$((height / cell_height)) $((width / cell_width))"
if [ "$(stty -F /dev/tty1 size 2>/dev/null || true)" = "$expected" ]; then
    exit 0
fi
/usr/bin/setfont -C /dev/tty1 "/usr/share/consolefonts/Lat15-TerminusBold$font.psf.gz" ||
    /usr/bin/setfont -C /dev/tty1 /usr/share/consolefonts/Lat15-TerminusBold16.psf.gz

#!/bin/sh
# The system disk is an overlay, where Docker can't use overlay2 and falls back to the slow, space-hungry vfs.
# When saved: mount the docker folder on the pool at /var/lib/docker and use the btrfs driver;
# temporary mode: use fuse-overlayfs; containers and images are gone after a restart.
set -eu
state=$(cat /run/live/yesnas-storage-status 2>/dev/null || true)
pool=/run/live/yesnas-pool
mkdir -p /etc/docker /var/lib/docker
set -- $state
if [ "${1:-}" = active ] && [ -n "${3:-}" ] && mountpoint -q "$pool"; then
    data="$pool/$3-docker"
    hold="$pool/.yesnas"
    if [ ! -d "$data" ]; then
        [ ! -d "$hold" ] || chattr -i "$hold"
        mkdir -p "$data"
    fi
    # the system is inside: lock this level so nobody can rename or delete it (its contents are read and written as usual)
    [ ! -d "$hold" ] || chattr +i "$hold" || true
    mountpoint -q /var/lib/docker || mount --bind "$data" /var/lib/docker
    driver=btrfs
else
    driver=fuse-overlayfs
fi
printf '{\n  "storage-driver": "%s"\n}\n' "$driver" >/etc/docker/daemon.json

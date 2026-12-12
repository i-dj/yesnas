#!/bin/bash
# Only build tools go in the build container; mmdebstrap installs the USB system separately in /work/rootfs, without them.
set -euo pipefail
export DEBIAN_FRONTEND=noninteractive
apt-get update
apt-get install -y --no-install-recommends \
    mmdebstrap ubuntu-keyring ca-certificates python3 \
    grub-pc-bin grub-efi-amd64-bin grub-common xorriso mtools dosfstools squashfs-tools zstd

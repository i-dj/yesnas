# Sourced by live-boot after it locates the image and before mounting the root overlay.
yesnas_setting()
{
    awk -v wanted="$1" '
        { sub(/\r$/, ""); sub(/^\357\273\277/, "") }
        /^[[:space:]]*\[/ { active = ($0 ~ /^[[:space:]]*\[persistence\][[:space:]]*$/); next }
        active && index($0, "=") {
            key = substr($0, 1, index($0, "=") - 1)
            gsub(/^[[:space:]]+|[[:space:]]+$/, "", key)
            if (key == wanted) {
                val = substr($0, index($0, "=") + 1)
                gsub(/^[[:space:]]+|[[:space:]]+$/, "", val)
            }
        }
        END { print val }
    ' /run/live/medium/config.ini
}

# The directory holds a saved system: rw and work are both there and owned by root, so nobody else can plant one
yesnas_saved()
{
    for part in "$1" "$1/rw" "$1/work"; do
        [ -d "$part" ] && [ ! -L "$part" ] && [ "$(stat -c %u "$part")" = 0 ] || return 1
    done
}

# A newly written USB stick doesn't know where a system was saved. List the saved systems on the
# Btrfs pools in /run/live/yesnas-found ("uuid directory last-used"), and start clean: the setup
# wizard asks whether to use one of them or start fresh, because an old one may no longer start.
yesnas_find()
{
    modprobe btrfs || return 1
    probe=/run/live/yesnas-probe
    list=/run/live/yesnas-found
    mkdir -p "$probe"
    tries=0
    while [ "$tries" -lt 8 ]; do
        btrfs device scan >/dev/null 2>&1 || true
        seen=" "
        : > "$list.new"
        for dev in $(blkid -t TYPE=btrfs -o device 2>/dev/null); do
            id=$(blkid -o value -s UUID "$dev")
            case "$seen" in *" $id "*) continue ;; esac
            # a multi-drive pool with a drive missing can't be mounted, and the kernel prints a screen of errors; skip it
            btrfs device ready "$dev" >/dev/null 2>&1 || continue
            mount -t btrfs -o ro,subvolid=5 "$dev" "$probe" 2>/dev/null || continue
            seen="$seen$id "
            for dir in .yesnas/system system; do
                if yesnas_saved "$probe/$dir"; then
                    used=0
                    for part in rw rw/etc rw/var/log rw/var/lib/postgresql; do
                        [ -d "$probe/$dir/$part" ] || continue
                        when=$(stat -c %Y "$probe/$dir/$part")
                        [ "$when" -gt "$used" ] && used=$when
                    done
                    printf '%s %s %s\n' "$id" "$dir" "$used" >> "$list.new"
                    break
                fi
            done
            umount "$probe"
        done
        if [ -s "$list.new" ]; then
            mv "$list.new" "$list"
            return 0
        fi
        tries=$((tries + 1))
        sleep 1
    done
    rm -f "$list.new"
    return 1
}

yesnas_storage()
{
    state=/run/live/yesnas-storage-status
    printf '%s\n' temporary > "$state"
    [ -z "${NOPERSISTENCE:-}" ] || return 1
    [ -f /run/live/medium/config.ini ] || return 1
    case "$(yesnas_setting enabled)" in
        true|yes|on|1)
            printf '%s\n' unavailable > "$state"
            pool_uuid=$(yesnas_setting filesystem_uuid)
            directory=$(yesnas_setting directory)
            ;;
        auto) yesnas_find; return 1 ;;
        *) return 1 ;;
    esac
    printf '%s\n' "$pool_uuid" | grep -Eq '^[a-fA-F0-9]{8}(-[a-fA-F0-9]{4}){3}-[a-fA-F0-9]{12}$' || return 1
    printf '%s\n' "$directory" | grep -Eq '^\.?[A-Za-z0-9_-]+(/[A-Za-z0-9_-]+)*$' || return 1
    pool_uuid=$(printf '%s' "$pool_uuid" | tr 'A-F' 'a-f')
    modprobe btrfs || return 1
    pool=/run/live/yesnas-pool
    mkdir -p "$pool"
    retries=0
    while [ "$retries" -lt 30 ]; do
        btrfs device scan >/dev/null 2>&1 || true
        if [ -b "/dev/disk/by-uuid/$pool_uuid" ] &&
            mount -t btrfs -o subvolid=5,noatime,compress=zstd "/dev/disk/by-uuid/$pool_uuid" "$pool" 2>/dev/null; then
            break
        fi
        retries=$((retries + 1))
        sleep 1
    done
    [ "$retries" -lt 30 ] || return 1
    # older versions kept it at the top of the pool, visible in Files and easy to delete; move it into the hidden .yesnas
    if [ "$directory" = system ]; then
        if [ ! -e "$pool/.yesnas/system" ] && yesnas_saved "$pool/system"; then
            mkdir -p -m 700 "$pool/.yesnas" && mv "$pool/system" "$pool/.yesnas/system" || true
        fi
        if [ ! -e "$pool/system" ] && yesnas_saved "$pool/.yesnas/system"; then
            directory=.yesnas/system
            if [ -d "$pool/system-docker" ] && [ ! -e "$pool/.yesnas/system-docker" ]; then
                mv "$pool/system-docker" "$pool/.yesnas/system-docker" || true
            fi
        fi
    fi
    location="$pool/$directory"
    if [ "$(readlink -f "$location")" != "$location" ] ||
        [ ! -d "$location" ] || [ -L "$location/rw" ] || [ -L "$location/work" ]; then
        umount "$pool"
        return 1
    fi
    cowdevice="$location"
    cow_fstype=none
    cow_mountopt=bind
    printf 'active %s %s\n' "$pool_uuid" "$directory" > "$state"
}

if ! yesnas_storage && [ "$(cat /run/live/yesnas-storage-status)" = unavailable ]; then
    log_warning_msg "YesNAS persistence pool unavailable. Changes are temporary."
fi

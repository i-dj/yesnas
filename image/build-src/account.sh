#!/bin/sh
# At boot, rename the account that runs YesNAS (uid 1000) to config.ini's [system] username,
# and make it the name of the first YesNAS administrator. Without it, use the name of the administrator made on the web page (/etc/yesnas/account).
# When the name can't be used, keep the old one and say so on the screen.
set -u
error=/run/yesnas-boot/account-error
mkdir -p -m 700 /run/yesnas-boot
rm -f "$error"
fail() { printf '%s\n' "$1" >"$error"; echo "$1" >&2; }

want=$(python3 -c '
import sys; sys.path.insert(0, "/usr/local/libexec")
from yesnas_config import load_config
print(load_config().get("system", "username", fallback="").strip())' 2>/dev/null) || want=
given=$want
[ -n "$want" ] || want=$(cat /etc/yesnas/account 2>/dev/null) || want=
now=$(getent passwd 1000 | cut -d: -f1)
[ -n "$now" ] || { fail "YesNAS account is missing"; exit 0; }

if [ -n "$want" ] && [ "$want" != "$now" ]; then
    # The account YesNAS made for the web user of that name (only for shared folders) gives up the name; the renamed one is used from now on
    hash=
    if getent passwd "$want" | cut -d: -f5 | grep -Eqx 'yesnas-[0-9]+'; then
        hash=$(getent shadow "$want" | cut -d: -f2) # the password comes along, so SSH works once turned on
        userdel "$want" || true
    fi
    if ! printf '%s' "$want" | grep -Eqx '[a-z][a-z0-9_-]{1,23}'; then
        fail "Username in config.ini: use 2-24 lowercase letters, digits, _ or -, starting with a letter"
    elif getent passwd "$want" >/dev/null || getent group "$want" >/dev/null; then
        fail "Username $want in config.ini is already used by the system"
    # move a home folder of that name out of the way first, or the rename fails
    elif [ -e "/home/$want" ] && ! mv "/home/$want" "/home/$want.old-$(date +%s)"; then
        fail "Could not rename account $now to $want"
    elif usermod -l "$want" -d "/home/$want" -m "$now" && groupmod -n "$want" "$now"; then
        [ -e "/var/lib/systemd/linger/$now" ] && mv "/var/lib/systemd/linger/$now" "/var/lib/systemd/linger/$want"
        case $hash in '$'*) usermod -p "$hash" "$want" ;; esac
        echo "Renamed account $now to $want"
        now=$want
    else
        fail "Could not rename account $now to $want"
    fi
fi
mkdir -p /var/lib/systemd/linger && : >"/var/lib/systemd/linger/$now"

env=/etc/yesnas/web.env
grep -v '^YESNAS_ADMIN=' "$env" >"$env.new" || true
[ -z "$given" ] || printf 'YESNAS_ADMIN=%s\n' "$now" >>"$env.new"
chown 1000:1000 "$env.new" && chmod 600 "$env.new" && mv "$env.new" "$env"

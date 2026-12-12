#!/usr/bin/python3
"""The static IP follows the Ethernet port with a cable.

When config.ini sets a static IP, usb-configure-network writes it to /run/yesnas-boot/static-ethernet
and every wired port gets an address automatically first. Every two seconds this checks which ports have a cable and picks one for the static IP:
  1. the port whose mac is set, if it has a cable;
  2. otherwise the port that already has the static IP, while it still has a cable;
  3. otherwise the port that got its cable first (by name, when several had one at boot).
The other ports still get an address automatically, so a wrong static IP still leaves a way to reach the device.
"""
import json
import subprocess
import time
from pathlib import Path

runtime = Path("/run/yesnas-boot")
settings_file = runtime / "static-ethernet"
chosen_file = runtime / "static-ethernet-port"
warning_file = runtime / "network-warning"
# sorts before usb-configure-network's 10-yesnas-* (automatic on every port); networkd uses the first match
rule = Path("/run/systemd/network/09-yesnas-static.network")
sys_net = Path("/sys/class/net")


def wired_ports():
    """Wired ports and whether each has a cable."""
    ports = {}
    for link in sorted(sys_net.iterdir()):
        try:
            if not (link / "device").exists() or (link / "type").read_text().strip() != "1":
                continue
            if (link / "wireless").exists() or (link / "phy80211").exists():
                continue
            mac = (link / "address").read_text().strip().lower()
            try:
                carrier = (link / "carrier").read_text().strip() == "1"
            except OSError:  # can't be read while the port is down
                carrier = False
            ports[link.name] = (mac, carrier)
        except OSError:
            continue
    return ports


def choose(ports, wanted_mac, current, plugged_at):
    live = [name for name, (_, carrier) in ports.items() if carrier]
    if wanted_mac:
        for name in live:
            if ports[name][0] == wanted_mac:
                return name
    if current in live:
        return current
    if live:
        return min(live, key=lambda name: (plugged_at.get(name, 0), name))
    return current if current in ports else ""


def write(path, text):
    if path.exists() and path.read_text() == text:
        return False
    tmp = path.with_suffix(".tmp")
    tmp.write_text(text, encoding="utf-8")
    tmp.chmod(0o644)
    tmp.replace(path)
    return True


def remove(path):
    if path.exists():
        path.unlink()
        return True
    return False


def networkctl(*args):
    subprocess.run(["networkctl", *args], check=False, timeout=30,
                   stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)


def main():
    plugged_at = {}
    current = rule.read_text().split("Name=", 1)[1].split()[0] if rule.exists() and "Name=" in rule.read_text() else ""
    while True:
        try:
            settings = json.loads(settings_file.read_text())
        except (OSError, ValueError):
            settings = None
        ports = wired_ports()
        now = time.monotonic()
        for name, (_, carrier) in ports.items():
            if carrier:
                plugged_at.setdefault(name, now)
            else:
                plugged_at.pop(name, None)
        old = current
        changed = False
        if settings is None:
            current = ""
            changed |= remove(rule)
            remove(chosen_file)
            remove(warning_file)
        else:
            wanted = settings.get("mac", "")
            current = choose(ports, wanted, current, plugged_at)
            if current:
                changed |= write(rule, f"[Match]\nName={current}\n\n[Network]\n{settings['network']}")
                write(chosen_file, current)
            wanted_port = next((name for name, (mac, _) in ports.items() if mac == wanted), "")
            if wanted and current and wanted_port != current:
                why = "has no cable" if wanted_port else "not found"
                write(warning_file, f"MAC {wanted} {why}; static IP on {current}")
            else:
                remove(warning_file)
        if changed:
            networkctl("reload")
            # reconfigure both ports: the old one back to automatic, the new one with the static IP
            networkctl("reconfigure", *[p for p in {old, current} if p and p in ports])
            print(f"Static IPv4 address on {current or 'no port'}", flush=True)
        time.sleep(2)


if __name__ == "__main__":
    main()

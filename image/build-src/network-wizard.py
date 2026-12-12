import configparser
from getpass import getpass
import hashlib
import io
import ipaddress
import json
from pathlib import Path
import re
import socket
import subprocess
import time

from yesnas_config import config_lock, load_config, save_config


def ask(prompt, default=""):
    answer = input(f"{prompt}{f' [{default}]' if default else ''}: ").strip()
    return answer or default


def list_adapters():
    result = []
    for path in sorted(Path("/sys/class/net").iterdir()):
        wireless = (path / "phy80211").exists() or (path / "wireless").exists()
        if wireless or ((path / "device").exists() and (path / "type").read_text().strip() == "1"):
            mac = (path / "address").read_text().strip()
            carrier = (path / "operstate").read_text().strip()
            result.append((path.name, "Wi-Fi" if wireless else "Ethernet", mac, carrier))
    return result


def scan_results(output):
    networks = {}
    for block in re.split(rb"(?m)^BSS ", output)[1:]:
        match = re.search(rb"(?m)^\s*SSID: ([^\r\n]*)", block)
        signal = re.search(rb"signal: (-?\d+(?:\.\d+)?) dBm", block)
        if not match or not match[1]:
            continue
        raw = re.sub(rb"\\x([a-fA-F0-9]{2})",
                     lambda code: bytes((int(code[1], 16),)), match[1])
        try:
            ssid = raw.decode("utf-8")
        except UnicodeDecodeError:
            continue
        if not ssid.isprintable() or ssid != ssid.strip():
            continue
        strength = float(signal[1]) if signal else -120
        rsn = bool(re.search(rb"(?m)^\s*RSN:", block))
        psk = bool(re.search(rb"(?m)Authentication suites:[^\n]*\bPSK\b", block))
        security = "WPA2-Personal" if rsn and psk else (
            "Other security" if rsn or b"Privacy" in block else "Open"
        )
        if ssid not in networks or (rsn and psk, strength) > networks[ssid][:2]:
            networks[ssid] = (rsn and psk, strength, security)
    return sorted(networks.items(), key=lambda entry: entry[1][1], reverse=True)


def scan_networks(interface):
    path = Path("/sys/class/net") / interface / "flags"
    was_up = bool(int(path.read_text().strip(), 16) & 1)
    if not was_up:
        subprocess.run(["ip", "link", "set", "dev", interface, "up"], check=True, timeout=5)
    try:
        deadline = time.monotonic() + 18
        networks = []
        for _ in range(2):
            result = subprocess.run(["iw", "dev", interface, "scan"], capture_output=True,
                                    timeout=max(1, deadline - time.monotonic()))
            networks = scan_results(result.stdout)
            if networks or result.returncode or time.monotonic() >= deadline:
                break
            time.sleep(1)
        if result.returncode:
            result = subprocess.run(["iw", "dev", interface, "scan", "dump"], check=True,
                                    capture_output=True, timeout=5)
            return scan_results(result.stdout)
        return networks
    finally:
        if not was_up:
            subprocess.run(["ip", "link", "set", "dev", interface, "down"], check=False, timeout=5)


def choose_wifi(interface):
    networks = []
    page = 0
    scan = True
    page_size = 7
    while True:
        if scan:
            print(f"\nScanning on {interface} (up to 18 seconds)...", flush=True)
            try:
                networks = scan_networks(interface)
            except (OSError, subprocess.SubprocessError):
                print("Could not scan this adapter. Try again or enter the SSID.")
                networks = []
            page = 0
            scan = False
        if not networks:
            print("No named Wi-Fi networks found.")
        start = page * page_size
        for index, (ssid, (_, strength, security)) in enumerate(networks[start:start + page_size], start + 1):
            print(f" {index:2}. {ssid[:25]:25} {strength:4.0f} dBm  {security}")
        options = "R Rescan | M Manual"
        if start:
            options += " | P Previous"
        if start + page_size < len(networks):
            options += " | N Next"
        answer = ask(f"\nNetwork number / {options}", "m" if not networks else "").lower()
        if answer == "r":
            scan = True
        elif answer == "n" and start + page_size < len(networks):
            page += 1
        elif answer == "p" and start:
            page -= 1
        elif answer == "m":
            ssid = ask("Wi-Fi network name (SSID)")
            return ssid, ask("Hidden network? (y/N)", "n").lower() == "y"
        elif answer.isascii() and answer.isdecimal() and 1 <= int(answer) <= len(networks):
            ssid, (supported, _, _) = networks[int(answer) - 1]
            if supported:
                return ssid, False
            print("Choose a WPA2-Personal network.")
        else:
            print("Choose a network number or one of the listed commands.")
        print()


def runtime_command(*args, **options):
    return subprocess.run(args, check=True, text=True, capture_output=True, timeout=15, **options).stdout


def apply_network(parser=None, reconnect=True):
    if reconnect:
        runtime_command("systemctl", "stop", "yesnas-wifi.service")
    if parser is None:
        runtime_command("systemctl", "restart", "usb-network.service")
    else:
        config = io.StringIO()
        parser.write(config)
        runtime_command("/usr/local/libexec/usb-configure-network", "--trial", input=config.getvalue())
    runtime_command("systemctl", "restart", "systemd-networkd.service")
    if reconnect:
        runtime_command("systemctl", "start", "yesnas-wifi.service")


def check_wifi(name, started):
    print("Connecting to Wi-Fi (up to 20 seconds)…", flush=True)
    deadline = time.monotonic() + 20
    while time.monotonic() < deadline:
        status = runtime_command("wpa_cli", "-i", name, "status") if (
            Path("/run/wpa_supplicant") / name
        ).exists() else ""
        if "wpa_state=COMPLETED" in status.splitlines():
            print("Wi-Fi authenticated.")
            return
        log = runtime_command("journalctl", "-u", "yesnas-wifi.service", "--no-pager",
                              "--since", f"@{started:.6f}", "-o", "cat")
        if "reason=WRONG_KEY" in log or "pre-shared key may be incorrect" in log:
            raise ValueError("Wi-Fi authentication failed. Check the password and try again.")
        if "CTRL-EVENT-AUTH-REJECT" in log or "CTRL-EVENT-ASSOC-REJECT" in log:
            raise ValueError("The access point rejected the connection. Check its security and access settings.")
        if "rfkill" in log.lower():
            raise ValueError("Wi-Fi may be blocked. Check the wireless switch or firmware settings.")
        time.sleep(0.5)
    if not status:
        raise ValueError("The Wi-Fi adapter did not start. Check the adapter and try again.")
    raise ValueError("Wi-Fi connection timed out. Check the SSID, signal and WPA2-Personal settings.")


def check_address(name, values):
    static = values["mode"] == "static"
    expected = ipaddress.IPv4Interface(values["address"]) if static else None
    gateway = values.get("gateway")
    print("Checking static IPv4…" if static else "Waiting for a DHCP lease (up to 20 seconds)…", flush=True)
    deadline = time.monotonic() + (12 if static else 20)
    while time.monotonic() < deadline:
        links = json.loads(runtime_command("ip", "-j", "addr", "show", "dev", name))
        if not links:
            raise ValueError("The selected network adapter is no longer available.")
        link = links[0]
        if "LOWER_UP" in link["flags"]:
            for address in link.get("addr_info", []):
                if address["family"] != "inet" or address["scope"] != "global":
                    continue
                interface = ipaddress.IPv4Interface(f"{address['local']}/{address['prefixlen']}")
                if static and interface != expected:
                    continue
                if address.get("dadfailed"):
                    raise ValueError("IPv4 address conflict. Choose a different address.")
                if address.get("tentative"):
                    continue
                if not static and not address.get("dynamic"):
                    continue
                if gateway:
                    check_gateway(name, interface.ip, gateway)
                print(f"IPv4 ready: {interface}")
                return
        elif "NO-CARRIER" in link["flags"] and not values.get("ssid"):
            raise ValueError("Ethernet has no link. Check the cable or switch port.")
        time.sleep(0.5)
    if static:
        raise ValueError("The static IPv4 address did not become usable. Check the link or choose another address.")
    raise ValueError("DHCP did not provide an IPv4 address. Check the router or try a static address.")


def check_gateway(name, source, gateway):
    # A UDP datagram triggers ARP even on gateways that discard ICMP.
    with socket.socket(socket.AF_INET, socket.SOCK_DGRAM) as probe:
        try:
            probe.setsockopt(socket.SOL_SOCKET, socket.SO_BINDTODEVICE, name.encode())
            probe.bind((str(source), 0))
            probe.sendto(b"", (gateway, 9))
        except OSError as error:
            raise ValueError(f"No route to gateway {gateway}. Check the address, prefix and gateway.") from error
    for _ in range(8):
        neighbors = json.loads(runtime_command("ip", "-j", "neigh", "show", "to", gateway, "dev", name))
        if any(entry.get("lladdr") and not
               {"FAILED", "INCOMPLETE"}.intersection(entry["state"]) for entry in neighbors):
            return
        time.sleep(0.5)
    raise ValueError(f"Gateway {gateway} did not answer on the local network. Check the static IPv4 settings.")


def ask_address():
    mode = ask("1. DHCP, 2. Static IPv4, B. Back", "1").lower()
    if mode == "b":
        return None
    if mode == "1":
        return {"mode": "dhcp"}
    if mode != "2":
        raise ValueError("Choose 1 for DHCP or 2 for static IPv4.")
    address = ask("IPv4 address/prefix (e.g. 192.168.1.50/24)")
    if "/" not in address:
        raise ValueError("Include the prefix length after /.")
    address = ipaddress.IPv4Interface(address)
    gateway = ask("Gateway (optional)")
    values = {"mode": "static", "address": str(address)}
    if gateway:
        gateway = ipaddress.IPv4Address(gateway)
        if gateway not in address.network or gateway == address.ip:
            raise ValueError("The gateway must be a different address on the same subnet.")
        values["gateway"] = str(gateway)
    dns = ask("DNS server addresses, separated by spaces (optional)").replace(",", " ")
    if dns:
        values["dns"] = " ".join(str(ipaddress.IPv4Address(item)) for item in dns.split())
    return values


def wifi_credentials(name, config):
    ssid, hidden = choose_wifi(name)
    password = getpass("WPA2-Personal password: ")
    if not 1 <= len(ssid.encode()) <= 32:
        raise ValueError("SSID must contain 1 to 32 bytes.")
    if not 8 <= len(password.encode()) <= 63 and not re.fullmatch(r"[0-9a-fA-F]{64}", password):
        raise ValueError("Enter a WPA2 password of 8 to 63 bytes, or a 64-digit hex key.")
    # keep only the key computed from the name and password; no plain password stays on the USB stick
    if not re.fullmatch(r"[0-9a-fA-F]{64}", password):
        password = hashlib.pbkdf2_hmac("sha1", password.encode(), ssid.encode(), 4096, 32).hex()
    values = {"enabled": "true", "interface": name, "ssid": ssid, "password": password.lower(),
              "hidden": "true" if hidden else "false"}
    country = config.get("wifi", "country", fallback="")
    if country:
        values["country"] = country
    return values


def trial_adapter(name, kind, mac):
    config = load_config()
    wireless = kind == "Wi-Fi"
    section = "wifi" if wireless else "network"
    changed = saved = False
    try:
        if wireless:
            values = wifi_credentials(name, config)
            config[section] = values | {"mode": "dhcp"}
            started = time.time()
            changed = True
            apply_network(config)
            check_wifi(name, started)
        else:
            values = {"mac": mac}

        while True:
            try:
                address = ask_address()
                if address is None:
                    return False
                candidate = values | address
                if not wireless or dict(config[section]) != candidate:
                    config[section] = candidate
                    changed = True
                    apply_network(config, reconnect=False)
                check_address(name, candidate)
            except ValueError as error:
                print(f"{error} Change the address settings or press B to go back.\n")
                continue
            break

        if address["mode"] == "static" and not address.get("gateway"):
            print("Local address verified. No default gateway was configured.")
        answer = input(f"Save verified {kind} settings to config.ini? [Y/n]: ").strip().lower()
        if answer in ("", "y", "yes"):
            with config_lock():
                latest = load_config()
                latest[section] = candidate
                save_config(latest)
            saved = True
            print("Settings saved.")
        return True
    finally:
        if changed and not saved:
            apply_network()
            print("Previous network settings restored.")


def size_text(value):
    for unit in ("B", "KB", "MB", "GB"):
        if value < 1024:
            return f"{value:.0f} {unit}"
        value /= 1024
    return f"{value:.1f} TB"


def storage_setup():
    from yesnas_pool_manager import SYSTEM, activate_persistence, btrfs_pools, disable_persistence, save_system, saved_system
    print("\x1b[2J\x1b[H\x1b[?25hYesNAS / System storage\n", flush=True)
    print("System changes, YesNAS settings and Docker data are kept in a directory on a Btrfs pool.")
    print("Create pools in YesNAS. Without a pool, every restart starts clean.\n")
    config = load_config()
    enabled = config.get("persistence", "enabled", fallback="").lower() in ("true", "yes", "on", "1")
    current_uuid = config.get("persistence", "filesystem_uuid", fallback="")
    current_dir = config.get("persistence", "directory", fallback="") or SYSTEM
    state = Path("/run/live/yesnas-storage-status")
    status = state.read_text().split()[0] if state.is_file() else "temporary"
    print(f"Now: {status}" + (f" ({current_uuid} / {current_dir})" if enabled else "") + "\n")
    pools = btrfs_pools()
    for index, pool in enumerate(pools, 1):
        mark = "  ← in use" if pool["uuid"] == current_uuid and enabled else ""
        name = pool["label"] or pool["uuid"]
        print(f"{index}. {name:24} {size_text(pool['size']):>9}  {', '.join(pool['devices'])}{mark}")
    if not pools:
        print("No Btrfs pool found.")
    choice = ask("\nPool number" + (" / O Turn off" if enabled else "") + " / B Back").lower()
    if choice == "o" and enabled:
        with config_lock():
            disable_persistence()
        print("Turned off. Restart YesNAS to start without the pool.")
        return
    if not choice.isascii() or not choice.isdecimal() or not 1 <= int(choice) <= len(pools):
        return
    pool = pools[int(choice) - 1]
    directory = ask("Directory in the pool", current_dir)
    if status != "active":
        saved = saved_system(pool["uuid"])
        if saved:
            # never overwrite a saved system
            if ask("This pool already holds a saved system. Use it? Y / N", "Y").lower() != "y":
                return
            with config_lock():
                activate_persistence(pool["uuid"], saved)
            print("Saved. Restart YesNAS to start from that system.")
            return
        print("Copying the current settings and database to the pool…", flush=True)
        save_system(pool["uuid"], directory)
        print("Saved. Restart YesNAS to keep running from this pool.")
        return
    with config_lock():
        activate_persistence(pool["uuid"], directory)
    print("Saved. Restart YesNAS to use this directory. The first start with a new directory is clean.")


def configure():
    print("\x1b[2J\x1b[H\x1b[?25hYesNAS / Setup\n", flush=True)
    print("Press Ctrl+C to return to the status screen.\n")
    choice = ask("1. Network  2. System storage  / B Back", "1").lower()
    if choice == "2":
        try:
            storage_setup()
        except ValueError as error:
            print(error)
        return
    if choice != "1":
        return
    print("\x1b[2J\x1b[H\x1b[?25hYesNAS / Network setup\n", flush=True)
    while True:
        adapters = list_adapters()
        if not adapters:
            print("No Ethernet or Wi-Fi adapter found.")
            return
        for index, (name, kind, mac, carrier) in enumerate(adapters, 1):
            print(f"{index}. {kind:8} {name:12} {mac}  {carrier}")
        choice = ask("\nAdapter number / B Back")
        if choice.lower() == "b":
            return
        if not choice.isascii() or not choice.isdecimal() or not 1 <= int(choice) <= len(adapters):
            print("Choose an adapter number from the list.\n")
            continue
        name, kind, mac, _ = adapters[int(choice) - 1]
        try:
            if trial_adapter(name, kind, mac):
                return
        except ValueError as error:
            print(f"{error} Select the adapter again to retry.\n")


def run_wizard():
    try:
        try:
            configure()
        except (OSError, subprocess.SubprocessError):
            print("Could not test, restore or save the settings. Check the adapter, pool and boot drive.")
        except configparser.Error:
            print("Could not parse config.ini. Check the file on the boot drive.")
        input("\nPress Enter to return to status.")
    except (KeyboardInterrupt, EOFError):
        pass
    finally:
        print("\x1b[2J\x1b[H\x1b[?25l", end="", flush=True)

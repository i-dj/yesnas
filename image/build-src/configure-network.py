#!/usr/bin/python3
import configparser
import hashlib
import ipaddress
import json
import os
from pathlib import Path
import re
import subprocess
import sys

from yesnas_config import config_lock, load_config, save_config

runtime = Path("/run/yesnas-boot")
networkd = Path("/run/systemd/network")
sys_net = Path("/sys/class/net")



def address_settings(settings):
    mode = settings.get("mode", "dhcp").lower()
    if mode == "dhcp":
        return "DHCP=ipv4\n\n[DHCPv4]\nClientIdentifier=mac\n"
    if mode == "static":
        address = ipaddress.IPv4Interface(settings["address"])
        gateway = settings.get("gateway", "")
        dns = settings.get("dns", "").replace(",", " ").split()
        result = ""
        if gateway:
            result += f"Gateway={ipaddress.IPv4Address(gateway)}\n"
        if dns:
            addresses = " ".join(str(ipaddress.IPv4Address(item)) for item in dns)
            result += f"DNS={addresses}\n"
        return result + f"\n[Address]\nAddress={address}\nDuplicateAddressDetection=ipv4\n"
    raise ValueError("mode must be dhcp or static")


def write_network(name, match, network):
    path = networkd / f"10-yesnas-{name}.network"
    path.write_text(
        f"[Match]\n{match}\n[Network]\n{network}", encoding="ascii"
    )
    path.chmod(0o644)


def ethernet(settings):
    mode = settings.get("mode", "dhcp").lower()
    if mode == "off":
        return
    network = address_settings(settings)
    mac = settings.get("mac", "").lower()
    if mac and not re.fullmatch(r"(?:[0-9a-f]{2}:){5}[0-9a-f]{2}", mac):
        raise ValueError("invalid Ethernet MAC address")
    match = "Type=ether\nKind=!veth bridge tun wireguard\n"
    if mode == "static":
        # yesnas-ethernet puts the static IP on the port with a cable (the mac port first, when set);
        # every port gets an address automatically first, so a wrong static IP still leaves a way to reach the device
        (runtime / "static-ethernet").write_text(json.dumps({"network": network, "mac": mac}), encoding="ascii")
        network = address_settings({"mode": "dhcp"})
    elif mac:
        match += f"MACAddress={mac}\n"
    write_network("ethernet", match, network)


def wifi(settings):
    if not settings.getboolean("enabled", fallback=False):
        return
    ssid = settings["ssid"].encode("utf-8")
    password = settings["password"].encode("utf-8")
    if not 1 <= len(ssid) <= 32:
        raise ValueError("SSID must contain 1 to 32 UTF-8 bytes")
    if re.fullmatch(rb"[0-9A-Fa-f]{64}", password):
        psk = password.decode("ascii").lower()
    elif 8 <= len(password) <= 63:
        psk = hashlib.pbkdf2_hmac("sha1", password, ssid, 4096, 32).hex()
    else:
        raise ValueError("password must contain 8 to 63 UTF-8 bytes, or be a 64-digit hex PSK")
    interface = settings.get("interface", "")
    if interface and not re.fullmatch(r"[A-Za-z0-9_.-]{1,15}", interface):
        raise ValueError("invalid Wi-Fi interface name")
    country = settings.get("country", "").upper()
    if country and not re.fullmatch(r"[A-Z]{2}", country):
        raise ValueError("country must be a two-letter code")
    hidden = int(settings.getboolean("hidden", fallback=False))
    network = address_settings(settings)
    match = "Type=wlan\n"
    if interface:
        match += f"Name={interface}\n"
    header = f"country={country}\n" if country else ""
    (runtime / "wifi-interface").write_text(interface, encoding="ascii")
    (runtime / "wpa.conf").write_text(
        f"{header}ctrl_interface=/run/wpa_supplicant\n"
        f"network={{\n    ssid={ssid.hex()}\n    psk={psk}\n"
        f"    key_mgmt=WPA-PSK\n    proto=RSN\n    scan_ssid={hidden}\n}}\n",
        encoding="ascii",
    )
    write_network("wifi", match, network)
    return psk if psk != password.decode("utf-8", "replace").lower() else None


def forget_password(psk):
    """Replace the plain Wi-Fi password in config.ini with its key; a failure doesn't stop the network."""
    try:
        with config_lock():
            parser = load_config()
            if parser.has_section("wifi") and parser["wifi"].get("password", "") != psk:
                parser["wifi"]["password"] = psk
                save_config(parser)
                print("Replaced the Wi-Fi password in config.ini with its key", flush=True)
    except (OSError, configparser.Error, subprocess.SubprocessError):
        print("Could not replace the Wi-Fi password in config.ini", flush=True)


def main():
    os.umask(0o077)
    runtime.mkdir(parents=True, exist_ok=True)
    networkd.mkdir(mode=0o755, parents=True, exist_ok=True)
    networkd.chmod(0o755)
    for name in ("configuration-error", "network-error", "wifi-error", "wifi-interface", "wpa.conf", "static-ethernet"):
        (runtime / name).unlink(missing_ok=True)
    for rule in networkd.glob("10-yesnas-*.network"):
        rule.unlink()
    try:
        if sys.argv[1:] == ["--trial"]:
            parser = configparser.ConfigParser(interpolation=None)
            parser.read_file(sys.stdin)
        else:
            parser = load_config()
    except (OSError, UnicodeError, configparser.Error):
        (runtime / "configuration-error").write_text("Could not read config.ini", encoding="ascii")
        raise SystemExit("Could not read config.ini")
    trial = sys.argv[1:] == ["--trial"]
    for section, configure in (("network", ethernet), ("wifi", wifi)):
        if not parser.has_section(section):
            continue
        try:
            psk = configure(parser[section])
            if psk and not trial:
                forget_password(psk)
        except (OSError, ValueError, KeyError):
            message = f"Check the [{section}] fields in config.ini"
            (runtime / f"{section}-error").write_text(message, encoding="ascii")
            print(message, flush=True)
            if sys.argv[1:] == ["--trial"]:
                raise SystemExit(1)
    print("Loaded network settings from config.ini", flush=True)


if __name__ == "__main__":
    main()

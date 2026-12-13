#!/usr/bin/python3
import json
import os
from pathlib import Path
import re
import select
import shutil
import subprocess
import sys
from threading import Thread
import time
import urllib.request
from unicodedata import combining, east_asian_width

from yesnas_metrics import counters
from yesnas_network_wizard import run_wizard

SGR = re.compile(r"(\x1b\[[0-9;]*m)")
# Linux virtual consoles use a 16-color palette rather than terminal RGB SGR.
# 11 is orange-300 for warnings and 9 is red-300 for failures, the same as the web pages.
LINUX_PALETTE = {
    0: "0b0d10", 7: "e7eaf0", 8: "7d8794", 9: "fca5a5", 10: "86efac",
    11: "fdba74", 14: "67e8f9", 15: "f4f6f9",
}
GRAY, WHITE, BOLD, URL, OK, WARN, FAIL = "90", "97", "1;97", "1;96", "92", "93", "91"
runtime = Path("/run/yesnas-boot")
sys_net = Path("/sys/class/net")


def read(path, default="—"):
    try:
        return "".join(ch for ch in Path(path).read_text().strip() if ch.isprintable()) or default
    except OSError:
        return default


def ipv4_addresses():
    try:
        return json.loads(subprocess.check_output(
            ["ip", "-j", "-4", "address", "show", "scope", "global"], timeout=2
        ))
    except (OSError, ValueError, subprocess.SubprocessError):
        return []


def wifi_state():
    if not (runtime / "wpa.conf").is_file():
        return "Disabled"
    interface = read(runtime / "wifi-active-interface", "")
    if not interface:
        return "Waiting for a wireless adapter"
    try:
        status = subprocess.check_output(
            ["wpa_cli", "-i", interface, "status"], stderr=subprocess.DEVNULL,
            text=True, timeout=2
        )
        state = next((line.partition("=")[2] for line in status.splitlines()
                      if line.startswith("wpa_state=")), "")
    except (OSError, subprocess.SubprocessError):
        state = ""
    if state == "COMPLETED":
        return f"Connected ({interface})"
    return f"Connecting ({interface})"


def paint(text, color):
    return f"\x1b[{color}m{text}\x1b[0m"


def cell_width(text):
    return sum(0 if combining(char) else 2 if east_asian_width(char) in ("W", "F")
               else 1 for char in text)


def fit(text, width, pad=False):
    parts = []
    remaining = width
    for index, part in enumerate(SGR.split(text)):
        if index % 2:
            parts.append(part)
            continue
        if cell_width(part) <= remaining:
            parts.append(part)
            remaining -= cell_width(part)
            continue
        for char in part:
            size = cell_width(char)
            if size > remaining:
                break
            parts.append(char)
            remaining -= size
        break
    return "".join(parts) + "\x1b[0m" + (" " * remaining if pad else "")


def field(label, value):
    return paint(f"{label:<10}", GRAY) + value


class ConsoleMetrics:
    """CPU needs two samples, so the first frame shows a dash."""

    def __init__(self):
        self.previous = None

    def line(self):
        current = counters()
        previous, self.previous = self.previous, current
        cpu = "—"
        if previous:
            total = current["cpu"]["total"] - previous["cpu"]["total"]
            idle = current["cpu"]["idle"] - previous["cpu"]["idle"]
            cpu = f"{max(0, min(100, 100 * (total - idle) / total)):.0f}%" if total > 0 else "0%"
        memory = current["memory"]
        used, total = memory["used"] / 2**30, max(1, memory["total"]) / 2**30
        return field("CPU", f"{cpu:<8}") + paint("Memory  ", GRAY) + f"{used:.1f} / {total:.1f} GB"


def uptime(minutes):
    days, hours, minutes = minutes // 1440, minutes // 60 % 24, minutes % 60
    plural = lambda n, word: f"{n} {word}" + ("s" if n != 1 else "")
    if days:
        return plural(days, "day") + (" " + plural(hours, "hour") if hours else "")
    if hours:
        return plural(hours, "hour") + (" " + plural(minutes, "minute") if minutes else "")
    return plural(minutes, "minute")


class BootFrom:
    """Which drive this start came from: with YesNAS on both a USB stick and an internal drive, the screen says which one runs."""

    def __init__(self):
        self.text = None

    def line(self):
        if self.text is None:
            self.text = self.find()
        return field("Boot", self.text) if self.text else ""

    @staticmethod
    def find():
        source = ""
        for where in ("/run/live/usb", "/run/live/medium"):
            try:
                out = subprocess.run(["findmnt", "-no", "SOURCE", "--mountpoint", where], capture_output=True, text=True, timeout=5).stdout.strip()
            except (OSError, subprocess.SubprocessError):
                out = ""
            if out.startswith("/dev/"):
                source = out
                break
        if not source:
            return ""
        try:
            disk = subprocess.run(["lsblk", "-ndo", "PKNAME", source], capture_output=True, text=True, timeout=5).stdout.strip()
            info = json.loads(subprocess.run(["lsblk", "-Jdno", "TRAN,MODEL", "/dev/" + disk], capture_output=True, text=True, timeout=5).stdout)["blockdevices"][0]
        except (OSError, subprocess.SubprocessError, ValueError, LookupError):
            return ""
        if info.get("tran") == "usb":
            return paint("USB stick", WHITE)
        model = " ".join((info.get("model") or "").split())
        return paint("Internal drive", WHITE) + (paint("  " + model, GRAY) if model else "")


boot_from = BootFrom()


def storage_line():
    state = read("/run/live/yesnas-storage-status", "temporary").split()[0]
    if Path("/run/live/yesnas-persist-pending").exists():
        return field("Storage", paint("Saved, used after restart", WARN))
    if state == "active":
        return field("Storage", paint("Saved on a pool", OK))
    if Path("/run/live/yesnas-found").is_file() and read("/run/live/yesnas-found", ""):
        return field("Storage", paint("Saved system found", WARN))
    if state == "unavailable":
        return field("Storage", paint("Pool not found, not saved", FAIL))
    return field("Storage", paint("Temporary, not saved", WARN))


def ports():
    """With two or more wired ports, one row naming them, gray when no cable is plugged in; empty when all have an address."""
    wired = []
    for device in sorted(sys_net.iterdir()):
        if (device / "device").exists() and read(device / "type") == "1" and not (
            (device / "wireless").exists() or (device / "phy80211").exists()
        ):
            wired.append(device.name)
    if len(wired) < 2:
        return []
    found = {link["ifname"]: [a["local"] for a in link["addr_info"]] for link in ipv4_addresses()}
    static = read(runtime / "static-ethernet-port", "")
    shown, calm = [], True
    for name in wired:
        if read(sys_net / name / "carrier", "0") != "1":
            shown.append(paint(name + " no cable", GRAY))
        elif found.get(name):
            shown.append(paint(name, WHITE) + (paint(" static", GRAY) if name == static else ""))
        else:
            shown.append(paint(name + " waiting", WARN))
            calm = False
    if calm and all(read(sys_net / name / "carrier", "0") == "1" for name in wired):
        return []
    return [field("Network", "   ".join(shown))]


def web_state():
    """None while the YesNAS web page can't be opened yet; otherwise its go.yesnas.com state:
    True once the address is sent, False while still trying, None when it is turned off."""
    try:
        with urllib.request.urlopen("http://127.0.0.1/api/v1/auth", timeout=1) as reply:
            my = json.load(reply).get("my")
    except (OSError, ValueError, AttributeError):
        return False, None
    return True, (bool(my.get("ok")) if isinstance(my, dict) else None)


class Version:
    """The version of the installed YesNAS, such as 0.5.1; checked again now and then, since an online update replaces it."""

    def __init__(self):
        self.text, self.checked = "", float("-inf")

    def get(self):
        if time.monotonic() - self.checked > 60:
            self.checked = time.monotonic()
            try:
                out = subprocess.run(["/usr/local/lib/yesnas/yesnas", "version-name"],
                                     capture_output=True, text=True, timeout=5).stdout.strip()
                self.text = out if re.fullmatch(r"[0-9][0-9A-Za-z.+-]*", out) else self.text
            except (OSError, subprocess.SubprocessError):
                pass
        return self.text


version = Version()


def unit_times(*units):
    """Each unit's state and when it started and finished, in seconds since boot (0 when not yet)."""
    out = {}
    try:
        text = subprocess.run(
            ["systemctl", "show", "-p", "Id,LoadState,ActiveState,InactiveExitTimestampMonotonic,ActiveEnterTimestampMonotonic", *units],
            capture_output=True, text=True, timeout=5).stdout
    except (OSError, subprocess.SubprocessError):
        return out
    for block in text.strip().split("\n\n"):
        values = dict(line.split("=", 1) for line in block.splitlines() if "=" in line)
        if values.get("LoadState") == "loaded":
            out[values["Id"]] = (values.get("ActiveState", ""), int(values.get("InactiveExitTimestampMonotonic") or 0) / 1e6,
                                 int(values.get("ActiveEnterTimestampMonotonic") or 0) / 1e6)
    return out


class BootSteps:
    """What startup is doing, step by step, with how long each took: shown until the web page opens."""

    def __init__(self):
        self.network = 0  # when the first address was seen

    def steps(self, has_address):
        """[(label, state, start, end)]: state is done, running, waiting or failed; times in seconds since boot."""
        now = time.monotonic()
        if has_address and not self.network:
            self.network = now
        try:
            manager = subprocess.run(["systemctl", "show", "-p", "UserspaceTimestampMonotonic"],
                                     capture_output=True, text=True, timeout=5).stdout
            userspace = int(manager.split("=", 1)[1]) / 1e6
        except (OSError, subprocess.SubprocessError, IndexError, ValueError):
            userspace = 0
        units = unit_times("systemd-udev-settle.service", "yesnas-usb.service", "yesnas-boot-update.service",
                           "postgresql.service", "yesnas-database.service", "user@1000.service")

        def unit(label, *names):
            found = [units[name] for name in names if name in units]
            if not found:
                return None
            if any(state == "failed" for state, _, _ in found):
                return label, "failed", found[0][1], 0
            start = found[0][1]
            if all(state == "active" and end for state, _, end in found):
                return label, "done", start, found[-1][2]
            return label, ("running" if start else "waiting"), start, 0

        toram = "toram" in read("/proc/cmdline", "").split()
        steps = [(("Copy the system into memory" if toram else "Load the system"), "done" if userspace else "running", 0, userspace),
                 unit("Detect drives", "systemd-udev-settle.service"),
                 unit("Look for a saved system", "yesnas-usb.service"),
                 ("Get a network address", "done" if self.network else "running", userspace, self.network),
                 unit("Update YesNAS programs", "yesnas-boot-update.service"),
                 unit("Start the database", "postgresql.service", "yesnas-database.service")]
        web = units.get("user@1000.service", ("", 0, 0))
        steps.append(("Start YesNAS", "running" if web[1] else "waiting", web[1], 0))
        steps = [step for step in steps if step]
        # a step that never started while a later one did isn't part of this boot
        return [step for i, step in enumerate(steps)
                if step[1] != "waiting" or not any(later[2] for later in steps[i + 1:])]


def step_lines(steps, width):
    now = time.monotonic()
    lines = []
    for label, state, start, end in steps:
        if state == "done":
            took = max(0, end - start)
            lines.append(paint(f"{label:<{width - 8}}", WHITE) + paint(f"{took:>6.0f} s", GRAY))
        elif state == "running":
            took = max(0, now - start) if start else 0
            lines.append(paint(f"{label:<{width - 8}}", BOLD) + paint(f"{took:>6.0f} s", URL))
        elif state == "failed":
            lines.append(paint(f"{label:<{width - 8}}", FAIL) + paint("failed".rjust(8), FAIL))
        else:
            lines.append(paint(label, GRAY))
    return lines


boot = BootSteps()


def status_details():
    wifi = wifi_state()
    rows = [line for line in (boot_from.line(), storage_line()) if line]
    if wifi != "Disabled":
        rows.append(field("Wi-Fi", paint(wifi, OK if wifi.startswith("Connected") else WARN)))
    rows.append(field("Uptime", uptime(int(time.monotonic()) // 60)))
    addresses = []
    for link in ipv4_addresses():
        name = link["ifname"]
        device = sys_net / name
        wireless = (device / "phy80211").exists() or (device / "wireless").exists()
        if "LOWER_UP" not in link["flags"] or (not wireless and not (device / "device").exists()):
            continue
        if wireless and wifi != f"Connected ({name})":
            continue
        addresses += [(f"http://{addr['local']}/", name) for addr in link["addr_info"]]
    rows[1:1] = ports()
    errors = [read(runtime / f"{name}-error", "")
              for name in ("configuration", "network", "wifi", "ssh", "system", "account", "usb")]
    # the port with a static IP goes first: it is the address people remember
    static = read(runtime / "static-ethernet-port", "")
    addresses.sort(key=lambda item: item[1] != static)
    progress, steps = "", []
    up, state = web_state() if addresses else (False, None)
    if not up:
        # the address only goes up once the page really opens, so people never get "page not found";
        # until then each startup step shows what it is doing and how long it takes
        steps = boot.steps(bool(addresses))
        addresses = []
    elif addresses:
        if state:
            addresses.insert(1, ("https://go.yesnas.com/", ""))
        elif state is False:
            progress = "Connecting to go.yesnas.com…"
    shown = [paint(message, FAIL) for message in errors if message]
    warning = read(runtime / "network-warning", "")
    if warning:
        shown.append(paint(warning, WARN))
    return rows, addresses, shown, progress, steps


class StatusCache:
    def __init__(self):
        self.details = status_details()
        Thread(target=self.refresh, daemon=True).start()

    def refresh(self):
        while True:
            time.sleep(3)
            self.details = status_details()


def display(monitor, columns=80, height=25, details=None):
    rows, addresses, errors, progress, steps = details if details is not None else status_details()
    margin = "    " if columns >= 72 else "  " if columns >= 44 else ""
    width = max(1, min(64, columns - len(margin) - 1))
    try:
        rows = [*rows[:-1], monitor.line(), rows[-1]]
    except (OSError, KeyError, ValueError):
        pass

    build = version.get()
    title = paint("YesNAS", BOLD)
    if build:
        title += " " * max(1, width - 6 - len(build)) + paint(build, GRAY)
    if addresses:
        url, name = addresses[0]
        link = [paint("Open in a browser", GRAY), paint(url, URL) + paint(f"  {name}", GRAY)]
        link += [paint(other, URL) if other.startswith("https") else paint(f"{other}  {n}", GRAY) for other, n in addresses[1:3]]
        if progress:
            link.append(paint(progress, GRAY))
    elif steps:
        link = [paint("Starting YesNAS", GRAY), *step_lines(steps, min(width, 44))]
    elif progress:
        link = [paint(progress, GRAY)]
    else:
        link = [paint("Waiting for a network address…", WARN)]
    hint = paint("Enter", WHITE) + paint("  Network and storage settings", GRAY)
    blocks = [[title], link, errors + rows, [hint]]
    blocks = [block for block in blocks if block]
    used = sum(map(len, blocks))
    gap = 2 if used + 2 * (len(blocks) - 1) <= height else 1 if used + len(blocks) - 1 <= height else 0
    lines = []
    for index, block in enumerate(blocks):
        if index:
            lines += [""] * gap
        lines += block
    top = max(0, (height - len(lines)) // 3)
    lines = ([""] * top + lines)[:height]
    return "\n".join(margin + fit(line, width) if line else "" for line in lines) + "\n"


if __name__ == "__main__":
    monitor = ConsoleMetrics()
    if "--once" in sys.argv:
        print(display(monitor), end="")
    else:
        if sys.stdout.isatty() and os.environ.get("TERM") == "linux":
            palette = "".join(f"\x1b]P{index:x}{rgb}" for index, rgb in LINUX_PALETTE.items())
            print(palette, end="")
        print("\x1b[2J\x1b[?25l", end="", flush=True)
        cache = StatusCache()
        last_font_check = 0
        while True:
            started = time.monotonic()
            geometry = read("/sys/class/graphics/fb0/virtual_size", "0,0")
            if geometry != "0,0" and started - last_font_check >= 3:
                subprocess.run(["/usr/local/libexec/yesnas-console-font", geometry], check=False)
                last_font_check = started
            size = shutil.get_terminal_size(fallback=(80, 25))
            rows = display(monitor, size.columns, size.lines, cache.details).splitlines()
            frame = "\r\n".join("\x1b[2K" + line for line in rows)
            print("\x1b[H" + frame + "\x1b[J", end="", flush=True)
            delay = max(0, started + 1 - time.monotonic())
            if select.select([sys.stdin], [], [], delay)[0]:
                if not sys.stdin.readline():
                    break
                run_wizard()

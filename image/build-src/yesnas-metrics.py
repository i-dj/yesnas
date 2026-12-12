from pathlib import Path
import re
import shutil
import socket
import time


def counters():
    cpu = [int(value) for value in Path("/proc/stat").read_text().splitlines()[0].split()[1:9]]
    memory = {key.rstrip(":"): int(value) * 1024 for key, value, *_ in
              (line.split() for line in Path("/proc/meminfo").read_text().splitlines())}
    receive = transmit = 0
    for line in Path("/proc/net/dev").read_text().splitlines()[2:]:
        name, _, counters = line.partition(":")
        device = Path("/sys/class/net") / name.strip()
        if not (device / "device").exists() and not (device / "phy80211").exists():
            continue
        counts = counters.split()
        receive += int(counts[0])
        transmit += int(counts[8])
    read = written = 0
    for line in Path("/proc/diskstats").read_text().splitlines():
        fields = line.split()
        if not re.fullmatch(r"(?:sd[a-z]+|vd[a-z]+|nvme\d+n\d+|mmcblk\d+|hd[a-z]+)", fields[2]):
            continue
        read += int(fields[5]) * 512
        written += int(fields[9]) * 512
    return {
        "time": time.monotonic(),
        "cpu": {"total": sum(cpu), "idle": cpu[3] + cpu[4]},
        "memory": {"total": memory["MemTotal"], "used": memory["MemTotal"] - memory["MemAvailable"]},
        "network": [receive, transmit], "disk": [read, written],
    }


def metrics():
    usage = shutil.disk_usage("/")
    state = Path("/run/live/yesnas-storage-status")
    return {
        **counters(), "hostname": socket.gethostname(),
        "root": {"total": usage.total, "free": usage.free},
        "persistence": state.read_text().strip() if state.is_file() else "temporary",
    }

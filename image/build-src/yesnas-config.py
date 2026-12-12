import configparser
from contextlib import contextmanager
import fcntl
import os
import tempfile
import subprocess
from pathlib import Path

LIVE = Path("/run/live/medium")
USB = Path("/run/live/usb")  # with toram the USB stick is mounted again here, see usb-medium.sh
LOCAL = Path("/etc/yesnas/config.ini")
DEFAULT = Path("/usr/share/usb-web/config.ini")


def medium():
    """The USB stick's data partition: mounted again with toram, otherwise the one live-boot mounted."""
    return USB if (USB / "config.ini").is_file() else LIVE


def config_path():
    if LOCAL.is_file() and not is_usb_config():
        return LOCAL
    for path in (medium() / "config.ini", DEFAULT):
        if path.is_file():
            return path
    return DEFAULT


def load_config():
    parser = configparser.ConfigParser(interpolation=None)
    with config_path().open(encoding="utf-8-sig") as source:
        parser.read_file(source)
    return parser


def is_usb_config():
    media = medium()
    if not (media / "config.ini").is_file():
        return False
    result = subprocess.run(
        ["findmnt", "-n", "-o", "FSTYPE", "--mountpoint", str(media)],
        text=True, capture_output=True, check=False,
    )
    return result.stdout.strip() == "vfat"


def save_config(parser):
    media = medium()
    medium_file = media / "config.ini"
    on_usb = is_usb_config()
    target = medium_file if on_usb else LOCAL
    if on_usb:
        subprocess.run(["mount", "-o", "remount,rw", str(media)], check=True)
    else:
        target.parent.mkdir(mode=0o700, parents=True, exist_ok=True)
    pending = None
    try:
        with tempfile.NamedTemporaryFile(
            mode="w", encoding="utf-8", dir=target.parent, delete=False
        ) as output:
            pending = Path(output.name)
            parser.write(output)
            output.flush()
            os.fsync(output.fileno())
        pending.replace(target)
        pending = None
        directory = os.open(target.parent, os.O_RDONLY | os.O_DIRECTORY)
        try:
            os.fsync(directory)
        finally:
            os.close(directory)
    finally:
        if pending:
            pending.unlink(missing_ok=True)
        if on_usb:
            subprocess.run(["mount", "-o", "remount,ro", str(media)], check=True)



@contextmanager
def config_lock():
    runtime = Path("/run/yesnas-boot")
    runtime.mkdir(mode=0o700, exist_ok=True)
    with (runtime / "config.lock").open("a") as lock:
        fcntl.flock(lock, fcntl.LOCK_EX)
        yield

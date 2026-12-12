import configparser
from pathlib import Path
import re
import subprocess

from yesnas_config import load_config

runtime = Path("/run/yesnas-boot")
runtime.mkdir(mode=0o700, exist_ok=True)
error = runtime / "system-error"
error.unlink(missing_ok=True)
try:
    hostname = load_config().get("system", "hostname", fallback="yesnas").lower()
    if not re.fullmatch(r"[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?", hostname):
        raise ValueError("Invalid hostname")
    subprocess.run(["/usr/bin/hostnamectl", "set-hostname", hostname], check=True)
except (OSError, ValueError, configparser.Error, subprocess.CalledProcessError):
    error.write_text("Check the [system] settings in config.ini", encoding="ascii")

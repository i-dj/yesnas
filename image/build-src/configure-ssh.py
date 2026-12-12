#!/usr/bin/python3
import configparser
import os
from pathlib import Path
import pwd
import re
import subprocess
import tempfile

from yesnas_config import load_config

runtime = Path("/run/yesnas-boot")
key_dir = Path("/run/yesnas-ssh-keys")
sudo_policy = Path("/etc/sudoers.d/90-yesnas-key-admin")


def run(*command, secret=None):
    subprocess.run(command, input=secret, text=True, check=True, capture_output=True)


def validate(settings):
    section = settings["ssh"]
    username = section.get("username", "root")
    password = section.get("password", "")
    auth = section.get("auth", "password").lower()
    port = section.getint("port", 22)
    if not re.fullmatch(r"[a-z_][a-z0-9_-]{0,30}", username):
        raise ValueError("Invalid SSH username.")
    if not 1 <= port <= 65535 or port in (80, 443):
        raise ValueError("The SSH port is invalid or conflicts with the web service.")
    if auth not in ("password", "publickey"):
        raise ValueError("Choose password or public-key authentication.")
    if (auth == "password" or password) and (
        len(password) < 12 or password != password.strip()
        or any(character in password for character in "\r\n\x00")
    ):
        raise ValueError("Use at least 12 characters for the SSH password, with no leading or trailing whitespace.")
    if username != "root":
        try:
            account = pwd.getpwnam(username)
        except KeyError:
            pass
        else:
            if not 1000 <= account.pw_uid < 65534:
                raise ValueError("Choose a regular user or root.")
    key = section.get("public_key", "")
    if auth == "publickey":
        if not re.fullmatch(r"(?:ssh-ed25519|ssh-rsa|ecdsa-sha2-nistp(?:256|384|521)) [A-Za-z0-9+/=]+(?: [^\r\n]*)?", key):
            raise ValueError("Enter a single valid OpenSSH public key.")
        with tempfile.NamedTemporaryFile(mode="w", encoding="utf-8") as public_key:
            public_key.write(key + "\n")
            public_key.flush()
            try:
                run("/usr/bin/ssh-keygen", "-l", "-f", public_key.name)
            except subprocess.CalledProcessError as error:
                raise ValueError("Invalid SSH public key.") from error
    return username, password, auth, port, key


def configure():
    settings = load_config()
    if not settings.getboolean("ssh", "enabled", fallback=False):
        return
    username, password, auth, port, key = validate(settings)
    if auth == "publickey":
        key_dir.mkdir(mode=0o755, exist_ok=True)
        key_dir.chmod(0o755)
        authorized = key_dir / username
        authorized.write_text(f"{key}\n", encoding="utf-8")
        authorized.chmod(0o644)

    if username != "root":
        try:
            pwd.getpwnam(username)
        except KeyError:
            run("/usr/sbin/useradd", "-m", "-s", "/bin/bash", "-G", "sudo", username)
        else:
            run("/usr/sbin/usermod", "-aG", "sudo", username)

    if password:
        run("/usr/sbin/chpasswd", secret=f"{username}:{password}\n")
    if auth == "publickey" and username != "root" and not password:
        sudo_policy.write_text(f"{username} ALL=(ALL:ALL) NOPASSWD: ALL\n", encoding="ascii")
        sudo_policy.chmod(0o440)

    host_key = Path("/etc/ssh/ssh_host_ed25519_key")
    if not host_key.is_file():
        run("/usr/bin/ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-f", str(host_key))
    Path("/run/sshd").mkdir(mode=0o755, exist_ok=True)
    sshd_config = runtime / "sshd.conf"
    sshd_config.write_text(
        f"Port {port}\nUsePAM yes\nKbdInteractiveAuthentication no\n"
        f"PasswordAuthentication {'yes' if auth == 'password' else 'no'}\n"
        f"PubkeyAuthentication {'yes' if auth == 'publickey' else 'no'}\n"
        f"PermitRootLogin {'yes' if username == 'root' else 'no'}\n"
        f"AuthenticationMethods {auth}\nAllowUsers {username}\nMaxAuthTries 3\n"
        f"AuthorizedKeysFile {key_dir}/%u\n"
        f"HostKey {host_key}\nSubsystem sftp internal-sftp\n",
        encoding="ascii",
    )
    run("/usr/sbin/sshd", "-t", "-f", str(sshd_config))


if __name__ == "__main__":
    os.umask(0o077)
    runtime.mkdir(exist_ok=True)
    error_file = runtime / "ssh-error"
    config = runtime / "sshd.conf"
    error_file.unlink(missing_ok=True)
    config.unlink(missing_ok=True)
    sudo_policy.unlink(missing_ok=True)
    try:
        configure()
    except (OSError, ValueError, configparser.Error, subprocess.CalledProcessError):
        config.unlink(missing_ok=True)
        sudo_policy.unlink(missing_ok=True)
        error_file.write_text("Check [ssh] port, username and credentials in config.ini", encoding="ascii")
        raise SystemExit("YesNAS SSH configuration rejected")
    if not config.is_file():
        raise SystemExit(1)

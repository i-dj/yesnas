package netfs

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// keyDir holds YesNAS's own SSH key; replaced with another place in tests.
var keyDir = dataDir

func ownKey() string { return filepath.Join(keyDir, "id_ed25519") }

// publicKey returns YesNAS's public key, generated on first use. Only root can read the private key.
func publicKey(ctx context.Context) (string, error) {
	if _, err := os.Stat(ownKey()); os.IsNotExist(err) {
		if err := os.MkdirAll(keyDir, 0o700); err != nil {
			return "", err
		}
		if out, err := exec.CommandContext(ctx, "ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-C", "yesnas", "-f", ownKey()).CombinedOutput(); err != nil {
			return "", errors.New("Couldn't generate a key: " + strings.TrimSpace(string(out)))
		}
	}
	b, err := os.ReadFile(ownKey() + ".pub")
	return strings.TrimSpace(string(b)), err
}

func checkKey(key string) error {
	switch {
	case key == "":
		return errors.New("Choose a private key file")
	case len(key) > 32<<10 || !strings.HasPrefix(strings.TrimSpace(key), "-----BEGIN ") || !strings.Contains(key, "PRIVATE KEY-----"):
		return errors.New("This isn't an OpenSSH or PEM private key. Don't choose a .pub or .ppk file.")
	}
	return nil
}

// inherit keeps the stored password and private key when modifying.
func (x *saved) inherit(old *saved) error {
	if x.cloud() {
		if x.Key == "" && x.Kind == old.Kind {
			x.Key = old.Key
		}
		return nil
	}
	if x.Auth != old.Auth || x.Kind != old.Kind {
		if x.Auth == "" && x.Pass == "" && x.User != "" && x.Kind != "nfs" && (old.Pass != "" || old.Auth != "") {
			return errors.New("Enter the password")
		}
		return nil
	}
	if x.Auth == "own" {
		if x.Key == "" { // the private key is not sent to the server, so it can be used even if the address changes
			x.Key = old.Key
			if x.Pass == "" {
				x.Pass = old.Pass
			}
		}
		return nil
	}
	if x.Pass != "" || x.Auth != "" {
		return nil
	}
	if x.Host != old.Host || x.User != old.User || x.Port != old.Port {
		if old.Pass != "" && x.User != "" { // do not send the stored password to another server
			return errors.New("The address or account changed. Enter the password again.")
		}
		return nil
	}
	x.Pass = old.Pass
	return nil
}

// failed translates rclone's output into a reason; the wording differs when logging in with a key.
func (x *saved) failed(out string) error {
	if x.Auth != "" {
		switch {
		case strings.Contains(out, "passphrase") || strings.Contains(out, "decryption password"):
			return errors.New("The private key is password-protected. Enter the correct key password.")
		case strings.Contains(out, "unable to authenticate"):
			return errors.New("The server didn't accept this key. Check the user name and make sure the public key has been added to the server.")
		case strings.Contains(out, "parse private key"):
			return errors.New("Couldn't read this private key")
		}
	}
	return reason(out)
}

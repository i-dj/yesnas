// Package config reads configuration from environment variables.
package config

import (
	"cmp"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

type Config struct {
	Addr         string // HTTP listen address
	HTTPS        int    // HTTPS port when never set on the web page
	DatabaseURL  string // PostgreSQL connection string
	DockerSocket string
	Stacks       string   // newly created Compose projects go here
	State        string   // identity of the encrypted tunnel; not included in backups
	Hosts        []string // domain names allowed for access, besides the IP and LAN names
	Admin        string   // the only name allowed when first creating the admin; empty means any
}

func FromEnv() (Config, error) {
	home, _ := os.UserHomeDir()
	cfg := Config{
		Stacks:       cmp.Or(os.Getenv("YESNAS_STACKS"), filepath.Join(home, "docker")),
		State:        cmp.Or(os.Getenv("YESNAS_STATE"), filepath.Join(home, ".local/share/yesnas")),
		Addr:         cmp.Or(os.Getenv("YESNAS_ADDR"), ":8088"),
		DatabaseURL:  os.Getenv("DATABASE_URL"),
		DockerSocket: cmp.Or(os.Getenv("DOCKER_SOCKET"), "/var/run/docker.sock"),
		Hosts:        strings.Fields(strings.ToLower(os.Getenv("YESNAS_HOSTS"))),
		Admin:        strings.TrimSpace(os.Getenv("YESNAS_ADMIN")),
	}
	cfg.HTTPS = 8443
	if s := os.Getenv("YESNAS_HTTPS"); s != "" {
		p, err := strconv.Atoi(s)
		if err != nil || p < 1 || p > 65535 {
			return cfg, errors.New("YESNAS_HTTPS must be a port number") // i18n:skip printed at startup, before there is a web page
		}
		cfg.HTTPS = p
	}
	if cfg.DatabaseURL == "" {
		return cfg, errors.New("DATABASE_URL is required") // i18n:skip printed at startup
	}
	return cfg, nil
}

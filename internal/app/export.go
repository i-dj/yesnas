package app

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"

	"yesnas/internal/config"
)

// export writes the system config to dir: the database (settings, users, shares and jobs) and each project's compose.yaml.
func export(ctx context.Context, cfg config.Config, dir string) error {
	f, err := os.OpenFile(filepath.Join(dir, "yesnas.sql"), os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	// the database is installed locally, and pg_dump is the same version as it
	cmd := exec.CommandContext(ctx, "pg_dump", "--clean", "--if-exists", "--no-owner", "--exclude-table-data=search", "--dbname="+cfg.DatabaseURL)
	cmd.Stdout = f
	if err := cmd.Run(); err != nil {
		return errors.New("Couldn't export the database")
	}
	list, _ := filepath.Glob(filepath.Join(cfg.Stacks, "*", "compose.yaml"))
	for _, p := range list {
		b, err := os.ReadFile(p)
		if err != nil {
			continue // another user's project
		}
		to := filepath.Join(dir, "compose", filepath.Base(filepath.Dir(p)))
		if err := errors.Join(os.MkdirAll(to, 0o700), os.WriteFile(filepath.Join(to, "compose.yaml"), b, 0o600)); err != nil {
			return err
		}
	}
	return f.Sync()
}

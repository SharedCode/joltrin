package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/sharedcode/joltrin/v5/tools/confighub"
)

// minBootstrapPasswordLen is the shortest root password accepted from the
// environment. The setup wizard only requires a non-empty password because a
// person types it; this one comes from a secret store, so it can be strong.
const minBootstrapPasswordLen = 16

// bootstrapRootFromEnv creates the root admin user from JOLTRIN_ROOT_PASSWORD
// when no config file exists yet, then writes the config so the server starts
// in login mode instead of waiting for a first-run wizard.
//
// Hosted deployments need this: the first-run wizard only accepts loopback
// callers, and a container on a distroless image has no shell to run it from.
// It does nothing once a config file exists, so it can never replace or reset
// an existing root password. The Azure deployment stores the literal "unset"
// in Key Vault when no secret was supplied; that counts as not set.
func bootstrapRootFromEnv(getenv func(string) string, configPath string) (bool, error) {
	password := strings.TrimSpace(getenv("JOLTRIN_ROOT_PASSWORD"))
	if password == "" || password == "unset" {
		return false, nil
	}
	dir, name := filepath.Dir(configPath), filepath.Base(configPath)
	if !filepath.IsLocal(name) || name == "." {
		return false, fmt.Errorf("invalid config filename")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return false, err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return false, err
	}
	defer root.Close()
	if info, err := root.Lstat(name); err == nil {
		if !info.Mode().IsRegular() {
			return false, fmt.Errorf("expected a regular config file")
		}
		return false, nil
	} else if !os.IsNotExist(err) {
		return false, err
	}
	if len(password) < minBootstrapPasswordLen {
		return false, fmt.Errorf("JOLTRIN_ROOT_PASSWORD must be at least %d characters", minBootstrapPasswordLen)
	}
	if err := ensureRootUserFromPassword(password); err != nil {
		return false, fmt.Errorf("seed root user: %w", err)
	}
	config.ConfigFile = configPath
	if err := writeCurrentConfig(func(_ string, cfg confighub.Config) error {
		return confighub.CreateConfig(root, name, cfg)
	}); err != nil {
		return false, fmt.Errorf("write config: %w", err)
	}
	return true, nil
}

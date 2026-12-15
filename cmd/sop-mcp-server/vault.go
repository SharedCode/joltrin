package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"runtime"

	"github.com/sharedcode/joltrin/v5/internal/pathsafety"
	"github.com/sharedcode/joltrin/v5/pgpkit"
	"github.com/sharedcode/joltrin/v5/tools/mcpserver"
)

// vaultOptions turns SOP_VAULT_KEY and SOP_VAULT_ACTIONS into the
// use_sealed_secret tool. SOP_VAULT_SIGNER requires every sealed message to be
// signed by that public key, and SOP_VAULT_PASSPHRASE_FILE unlocks a
// passphrase-protected key. With none of them set it adds nothing.
func vaultOptions(getenv func(string) string) ([]mcpserver.Option, error) {
	keyPath, actionsPath := getenv("SOP_VAULT_KEY"), getenv("SOP_VAULT_ACTIONS")
	if keyPath == "" && actionsPath == "" {
		return nil, nil
	}
	if keyPath == "" || actionsPath == "" {
		return nil, errors.New("SOP_VAULT_KEY and SOP_VAULT_ACTIONS must be set together")
	}
	if runtime.GOOS != "windows" {
		fi, err := os.Stat(keyPath)
		if err != nil {
			return nil, fmt.Errorf("SOP_VAULT_KEY: %w", err)
		}
		if fi.Mode().Perm()&0o077 != 0 {
			return nil, fmt.Errorf("SOP_VAULT_KEY: %s is readable by others, run chmod 600", keyPath)
		}
	}
	key, err := readKey(keyPath)
	if err != nil {
		return nil, fmt.Errorf("SOP_VAULT_KEY: %w", err)
	}
	if pf := getenv("SOP_VAULT_PASSPHRASE_FILE"); pf != "" {
		pass, err := readPassphrase(pf)
		if err != nil {
			return nil, fmt.Errorf("SOP_VAULT_PASSPHRASE_FILE: %w", err)
		}
		if key, err = pgpkit.Unprotect(key, pass); err != nil {
			return nil, fmt.Errorf("SOP_VAULT_KEY: %w", err)
		}
	}
	data, err := pathsafety.ReadFile(actionsPath)
	if err != nil {
		return nil, fmt.Errorf("SOP_VAULT_ACTIONS: %w", err)
	}
	var actions map[string]mcpserver.VaultAction
	if err := json.Unmarshal(data, &actions); err != nil {
		return nil, fmt.Errorf("SOP_VAULT_ACTIONS: %w", err)
	}
	v := &mcpserver.Vault{PrivateKey: key, Actions: actions}
	if sp := getenv("SOP_VAULT_SIGNER"); sp != "" {
		if v.SignerPublic, err = readKey(sp); err != nil {
			return nil, fmt.Errorf("SOP_VAULT_SIGNER: %w", err)
		}
	}
	if err := v.Validate(); err != nil {
		return nil, err
	}
	return []mcpserver.Option{mcpserver.WithVault(v)}, nil
}

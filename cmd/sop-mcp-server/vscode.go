package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// installVSCodeConfig adds Joltrin to dir/.vscode/mcp.json, the file VS Code
// reads for MCP servers in agent mode. Other servers in the file are kept. A
// file that is not plain JSON (VS Code also allows comments there) is left
// alone and reported, because rewriting it would drop the comments.
func installVSCodeConfig(dir, exe string, env []string) (string, error) {
	path := filepath.Join(dir, ".vscode", "mcp.json")
	cfg := map[string]any{}
	if b, err := os.ReadFile(path); err == nil {
		if err := json.Unmarshal(b, &cfg); err != nil {
			return path, fmt.Errorf("%s is not plain JSON (%v). Add this server by hand: command %q", path, err, exe)
		}
	} else if !os.IsNotExist(err) {
		return path, err
	}
	servers, _ := cfg["servers"].(map[string]any)
	if servers == nil {
		servers = map[string]any{}
	}
	entry := map[string]any{"type": "stdio", "command": exe}
	if len(env) > 0 {
		m := map[string]string{}
		for _, kv := range env {
			if k, v, ok := strings.Cut(kv, "="); ok {
				m[k] = v
			}
		}
		entry["env"] = m
	}
	servers["joltrin"] = entry
	cfg["servers"] = servers
	out, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return path, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return path, err
	}
	return path, os.WriteFile(path, append(out, '\n'), 0o644)
}

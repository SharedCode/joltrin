package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/sharedcode/joltrin/v5/internal/pathsafety"
)

// installVSCodeConfig adds Joltrin to dir/.vscode/mcp.json, the file VS Code
// reads for MCP servers in agent mode. Other servers in the file are kept. A
// file that is not plain JSON (VS Code also allows comments there) is left
// alone and reported, because rewriting it would drop the comments.
func installVSCodeConfig(dir, exe string, env []string) (string, error) {
	return installMCPConfig(filepath.Join(dir, ".vscode", "mcp.json"), "servers", true, exe, env)
}

// installCursorConfig adds Joltrin to dir/.cursor/mcp.json, which Cursor reads
// for a project. Cursor keys its servers under "mcpServers".
func installCursorConfig(dir, exe string, env []string) (string, error) {
	return installMCPConfig(filepath.Join(dir, ".cursor", "mcp.json"), "mcpServers", false, exe, env)
}

// installAntigravityConfig adds Joltrin to dir/mcp_config.json, the file
// Antigravity reads for MCP servers. It keys servers under "mcpServers".
func installAntigravityConfig(dir, exe string, env []string) (string, error) {
	return installMCPConfig(filepath.Join(dir, "mcp_config.json"), "mcpServers", false, exe, env)
}

// installCopilotConfig adds Joltrin to dir/mcp-config.json in the form that
// copilot mcp add writes. Without "tools" the agent is offered none of them.
func installCopilotConfig(dir, exe string, env []string) (string, error) {
	extra := map[string]any{"type": "local", "args": []string{}, "tools": []string{"*"}}
	return installMCPEntry(filepath.Join(dir, "mcp-config.json"), "mcpServers", extra, exe, env)
}

func installMCPConfig(path, key string, withType bool, exe string, env []string) (string, error) {
	if withType {
		return installMCPEntry(path, key, map[string]any{"type": "stdio"}, exe, env)
	}
	return installMCPEntry(path, key, nil, exe, env)
}

// installMCPEntry adds the joltrin entry under key and keeps the rest of the
// file. extra holds the fields one client needs beyond command and env.
func installMCPEntry(path, key string, extra map[string]any, exe string, env []string) (string, error) {
	cfg := map[string]any{}
	if b, err := pathsafety.ReadFile(path); err == nil {
		if err := decodeSettings(b, &cfg); err != nil {
			return path, fmt.Errorf("%s is not plain JSON (%v). Add this server by hand: command %q", path, err, exe)
		}
	} else if !os.IsNotExist(err) {
		return path, err
	}
	servers, _ := cfg[key].(map[string]any)
	if servers == nil {
		servers = map[string]any{}
	}
	entry := map[string]any{"command": exe}
	for k, v := range extra {
		entry[k] = v
	}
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
	cfg[key] = servers
	out, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return path, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return path, err
	}
	return path, pathsafety.WriteFile(path, append(out, '\n'), 0o600)
}

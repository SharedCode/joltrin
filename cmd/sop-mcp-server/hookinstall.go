package main

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/sharedcode/joltrin/v5/internal/pathsafety"
)

func installCodexHook(exe string, args []string) (string, error) {
	base := os.Getenv("CODEX_HOME")
	if base == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		base = filepath.Join(home, ".codex")
	}
	path := filepath.Join(base, "hooks.json")
	commandArgs := append([]string{"hook", "--client", "codex", managedHookFlag("codex")}, args...)
	command := hookCommandLine(exe, commandArgs)
	return path, installCodexHookAt(path, command, windowsCommandLine(exe, commandArgs))
}

func installGeminiHook(exe string, args []string) (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	path := filepath.Join(home, ".gemini", "settings.json")
	command := hookCommandLine(exe, append([]string{"hook", "--client", "gemini", managedHookFlag("gemini")}, args...))
	return path, installGeminiHookAt(path, command)
}

// installCodexFinishGuard runs testguard when Codex finishes a turn. The
// Stop event has no matcher. Codex gives a hook one second by default, so the
// git diff gets 30.
func installCodexFinishGuard(exe string, args []string) (string, error) {
	base := os.Getenv("CODEX_HOME")
	if base == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		base = filepath.Join(home, ".codex")
	}
	path := filepath.Join(base, "hooks.json")
	command := hookCommandLine(exe, append([]string{"hook", "--client", "codex", managedHookFlag("codex")}, args...))
	return path, addGroupedHook(path, "hooks", "Stop", "", "codex", command, windowsCommandLine(exe, append([]string{"hook", "--client", "codex", managedHookFlag("codex")}, args...)), 30, "Checking tests with Joltrin")
}

// installGeminiFinishGuard runs testguard on Gemini CLI's AfterAgent event,
// which fires once per turn after the final response. A block there makes
// Gemini retry the turn with the reason as the next prompt.
func installGeminiFinishGuard(exe string, args []string) (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	path := filepath.Join(home, ".gemini", "settings.json")
	command := hookCommandLine(exe, append([]string{"hook", "--client", "gemini", managedHookFlag("gemini")}, args...))
	return path, addGroupedHook(path, "hooks", "AfterAgent", "*", "gemini", command, "", 30000, "Checking tests with Joltrin")
}

func installAntigravityHook(exe string, args []string) (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	path := filepath.Join(home, ".gemini", "config", "hooks.json")
	command := hookCommandLine(exe, append([]string{"hook", "--client", "antigravity", managedHookFlag("antigravity")}, args...))
	return path, installAntigravityHookAt(path, command)
}

func installCodexHookAt(path, command string, commandWindows ...string) error {
	var windows string
	if len(commandWindows) > 0 {
		windows = commandWindows[0]
	}
	return addGroupedHook(path, "hooks", "PreToolUse", "^Bash$", "codex", command, windows, 10, "Checking command with Joltrin")
}

func installGeminiHookAt(path, command string) error {
	return addGroupedHook(path, "hooks", "BeforeTool", "^run_shell_command$", "gemini", command, "", 10000, "Checking command with Joltrin")
}

func addGroupedHook(path, rootKey, event, matcher, client, command, commandWindows string, timeout int, status string) error {
	root, err := readHookConfig(path)
	if err != nil {
		return err
	}
	config, ok := root[rootKey].(map[string]any)
	if !ok && root[rootKey] != nil {
		return fmt.Errorf("%s in %s must be an object", rootKey, path)
	}
	if config == nil {
		config = map[string]any{}
	}
	groups, ok := config[event].([]any)
	if !ok && config[event] != nil {
		return fmt.Errorf("%s.%s in %s must be an array", rootKey, event, path)
	}
	groups = removeClientHook(groups, client)
	handler := map[string]any{"type": "command", "command": command, "timeout": timeout}
	if commandWindows != "" {
		handler["commandWindows"] = commandWindows
	}
	if status != "" {
		handler["statusMessage"] = status
	}
	group := map[string]any{"hooks": []any{handler}}
	if matcher != "" {
		group["matcher"] = matcher
	}
	groups = append(groups, group)
	config[event] = groups
	root[rootKey] = config
	return writeHookConfig(path, root)
}

func hookCommandLine(exe string, args []string) string {
	if runtime.GOOS == "windows" {
		return windowsCommandLine(exe, args)
	}
	return commandLine(shellQuote(exe), args)
}

func windowsCommandLine(exe string, args []string) string {
	parts := append([]string{exe}, args...)
	for i, part := range parts {
		if strings.ContainsAny(part, " \t&|<>^()") {
			parts[i] = `"` + strings.ReplaceAll(part, `"`, `\"`) + `"`
		}
	}
	return strings.Join(parts, " ")
}

func installAntigravityHookAt(path, command string) error {
	root, err := readHookConfig(path)
	if err != nil {
		return err
	}
	const key = "joltrin-risk-gate"
	config := map[string]any{}
	if value, exists := root[key]; exists {
		var ok bool
		config, ok = value.(map[string]any)
		if !ok {
			return fmt.Errorf("%s in %s must be an object", key, path)
		}
	}
	groups, ok := config["PreToolUse"].([]any)
	if !ok && config["PreToolUse"] != nil {
		return fmt.Errorf("%s.PreToolUse in %s must be an array", key, path)
	}
	groups = removeClientHook(groups, "antigravity")
	config["PreToolUse"] = append(groups, map[string]any{
		"matcher": "^run_command$",
		"hooks":   []any{map[string]any{"type": "command", "command": command, "timeout": 10}},
	})
	root[key] = config
	return writeHookConfig(path, root)
}

func removeClientHook(groups []any, client string) []any {
	out := make([]any, 0, len(groups)+1)
	for _, raw := range groups {
		group, ok := raw.(map[string]any)
		if !ok {
			out = append(out, raw)
			continue
		}
		handlers, ok := group["hooks"].([]any)
		if !ok {
			out = append(out, raw)
			continue
		}
		kept := make([]any, 0, len(handlers))
		for _, rawHandler := range handlers {
			handler, _ := rawHandler.(map[string]any)
			command, _ := handler["command"].(string)
			if !isManagedClientHook(command, client) {
				kept = append(kept, rawHandler)
			}
		}
		if len(kept) == 0 {
			continue
		}
		group["hooks"] = kept
		out = append(out, group)
	}
	return out
}

func hasClientHook(raw any, client string) bool {
	groups, _ := raw.([]any)
	for _, group := range groups {
		m, _ := group.(map[string]any)
		for _, rawHandler := range asAnySlice(m["hooks"]) {
			h, _ := rawHandler.(map[string]any)
			command, _ := h["command"].(string)
			if isManagedClientHook(command, client) {
				return true
			}
		}
	}
	return false
}

func isManagedClientHook(command, client string) bool {
	for _, field := range strings.Fields(command) {
		if field == managedHookFlag(client) {
			return true
		}
	}
	return false
}

func managedHookFlag(client string) string {
	return "--joltrin-managed-" + client + "-hook"
}

func asAnySlice(v any) []any {
	items, _ := v.([]any)
	return items
}

// decodeSettings reads a settings file that is going to be written back. A plain
// json.Unmarshal turns a long number, such as an id, into a rounded one.
func decodeSettings(b []byte, v *map[string]any) error {
	if !json.Valid(b) {
		return json.Unmarshal(b, v) // for its error, which names the place
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	return dec.Decode(v)
}

func readHookConfig(path string) (map[string]any, error) {
	resolved, err := filepath.EvalSymlinks(path)
	if errors.Is(err, os.ErrNotExist) {
		return map[string]any{}, nil
	}
	if err != nil {
		return nil, err
	}
	data, err := pathsafety.ReadFile(resolved)
	if errors.Is(err, os.ErrNotExist) {
		return map[string]any{}, nil
	}
	if err != nil {
		return nil, err
	}
	root := map[string]any{}
	if len(strings.TrimSpace(string(data))) > 0 {
		if err := decodeSettings(data, &root); err != nil {
			return nil, fmt.Errorf("%s is not valid JSON, left alone", path)
		}
	}
	return root, nil
}

func writeHookConfig(path string, root map[string]any) error {
	data, err := json.MarshalIndent(root, "", "  ")
	if err != nil {
		return err
	}
	target := path
	// Resolve an existing target before the atomic rename so dotfile-managed
	// configs keep pointing at the updated file. A dangling symlink is resolved
	// to its destination so the first write creates the linked-to file.
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		target = resolved
	} else if errors.Is(err, os.ErrNotExist) {
		parent, openErr := os.OpenRoot(filepath.Dir(path))
		if openErr != nil && !errors.Is(openErr, os.ErrNotExist) {
			return openErr
		}
		if openErr == nil {
			defer parent.Close()
			if info, lstatErr := parent.Lstat(filepath.Base(path)); lstatErr == nil && info.Mode()&os.ModeSymlink != 0 {
				linkTarget, readErr := parent.Readlink(filepath.Base(path))
				if readErr != nil {
					return readErr
				}
				if !filepath.IsAbs(linkTarget) {
					linkTarget = filepath.Join(filepath.Dir(path), linkTarget)
				}
				target = filepath.Clean(linkTarget)
			}
		}
	} else {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
		return err
	}
	dir, err := os.OpenRoot(filepath.Dir(target))
	if err != nil {
		return err
	}
	defer dir.Close()
	name := filepath.Base(target)
	mode := os.FileMode(0600)
	if info, err := dir.Lstat(name); err == nil {
		if !info.Mode().IsRegular() {
			return fmt.Errorf("expected a regular hook config at %s", target)
		}
		mode = info.Mode().Perm()
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	tmp := ".joltrin-" + rand.Text() + ".tmp"
	tmpFile, err := dir.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer dir.Remove(tmp)
	if err := tmpFile.Chmod(mode); err != nil {
		_ = tmpFile.Close()
		return err
	}
	if _, err := tmpFile.Write(append(data, '\n')); err != nil {
		_ = tmpFile.Close()
		return err
	}
	if err := tmpFile.Close(); err != nil {
		return err
	}
	return dir.Rename(tmp, name)
}

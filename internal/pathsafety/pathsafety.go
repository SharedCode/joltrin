// Package pathsafety guards destructive filesystem operations against a
// catastrophic path value. Database storage paths are legitimately allowed
// to point anywhere on disk (an operator chooses where their data lives),
// so this is a narrow safety net against an empty, root, or well-known
// system directory reaching os.RemoveAll, not a containment boundary.
package pathsafety

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// dangerousTargetList holds paths that must never be handed to
// os.RemoveAll, even indirectly through a config value a caller supplied.
var dangerousTargetList = []string{
	"/", "/bin", "/boot", "/dev", "/etc", "/lib", "/lib64", "/proc",
	"/root", "/sbin", "/sys", "/usr", "/var", "/home", "/Users",
	"/System", "/Library", "/Applications", "/opt",
	`C:\`, `C:\Windows`, `C:\Program Files`, `C:\Program Files (x86)`,
}

// normalizeSlashes gives a path a deterministic, OS-independent form for
// comparison against dangerousTargetList: filepath.ToSlash only replaces
// os.PathSeparator, which is '/' on non-Windows, so it silently does
// nothing to a backslash path when this code happens to be running on
// Unix. A plain string replace does the same job regardless of which OS
// the process is currently running on.
func normalizeSlashes(s string) string {
	return strings.ReplaceAll(s, `\`, "/")
}

var dangerousTargets = func() map[string]bool {
	m := make(map[string]bool, len(dangerousTargetList))
	for _, p := range dangerousTargetList {
		m[p] = true
		m[normalizeSlashes(p)] = true
	}
	return m
}()

// RejectDangerous errors out on an empty path, the filesystem root, a
// well-known top-level system directory, or the current user's home
// directory. It does not otherwise restrict where the path may point.
func RejectDangerous(path string) error {
	trimmed := strings.TrimSpace(path)
	if trimmed == "" {
		return fmt.Errorf("empty path")
	}

	// Checked in its own OS-independent, slash-normalized form first.
	// filepath.Abs below resolves a path using the current OS's own
	// semantics, so a Unix-style value like "/etc" running on Windows
	// becomes something like "C:\etc" via drive-relative resolution -
	// which matches nothing in dangerousTargets, silently letting through
	// exactly the kind of well-known dangerous path this package exists
	// to block. A path value isn't guaranteed to match the OS it's
	// running on (cross-platform config, a copy-pasted path, a WSL-style
	// value reaching native Windows code), so this check doesn't depend
	// on the runtime OS's path resolution at all.
	if dangerousTargets[normalizeSlashes(trimmed)] {
		return fmt.Errorf("refusing to remove protected directory %q", trimmed)
	}

	abs, err := filepath.Abs(trimmed)
	if err != nil {
		return fmt.Errorf("cannot resolve path %q: %w", path, err)
	}
	clean := filepath.Clean(abs)
	if clean == string(filepath.Separator) || dangerousTargets[clean] {
		return fmt.Errorf("refusing to remove protected directory %q", clean)
	}
	if home, err := os.UserHomeDir(); err == nil && clean == filepath.Clean(home) {
		return fmt.Errorf("refusing to remove the user's home directory")
	}
	return nil
}

// RemoveAll runs RejectDangerous before calling os.RemoveAll.
func RemoveAll(path string) error {
	if err := RejectDangerous(path); err != nil {
		return err
	}
	return os.RemoveAll(path)
}

// OpenFile lets the operator choose the directory but prevents a link in
// the final component from redirecting access outside that directory. The
// directory part may be any path, including a relative one such as
// "sub/file.txt", because the operator picks where data lives. Only the last
// element is confined. Special mode bits (setuid, setgid, sticky) are dropped
// on purpose by mode.Perm(). Closing the Root does not close the returned
// file, which has its own descriptor.
func OpenFile(path string, flags int, mode os.FileMode) (*os.File, error) {
	dir, name := filepath.Split(filepath.FromSlash(path))
	if dir == "" {
		dir = "."
	}
	if !filepath.IsLocal(name) || name == "." {
		return nil, &os.PathError{Op: "open", Path: path, Err: os.ErrInvalid}
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	f, err := root.OpenFile(name, flags, mode.Perm())
	// On macOS, creating a file through os.Root can fail with "no such file"
	// when another process creates it at the same moment. It is there by then.
	for range 10 {
		if flags&os.O_CREATE == 0 || !errors.Is(err, os.ErrNotExist) {
			break
		}
		f, err = root.OpenFile(name, flags, mode.Perm())
	}
	return f, err
}

func Open(path string) (*os.File, error) {
	return OpenFile(path, os.O_RDONLY, 0)
}

func ReadFile(path string) ([]byte, error) {
	f, err := Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(f)
}

func WriteFile(path string, data []byte, mode os.FileMode) error {
	f, err := OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, mode)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

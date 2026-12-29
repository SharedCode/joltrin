package main

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

// These tests run scripts/install.sh against a local server that plays the
// release host. They check how the installer fails: it has to stop with a plain
// message and leave nothing new, and a failed upgrade has to keep the binary
// that already works.

type fakeRelease struct {
	gz      []byte // what the .gz asset serves
	sumsFor []byte // the bytes the checksum file vouches for
	noSums  bool
}

func newRelease(t *testing.T, script string) fakeRelease {
	t.Helper()
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	zw.Write([]byte(script))
	zw.Close()
	return fakeRelease{gz: buf.Bytes(), sumsFor: buf.Bytes()}
}

func (r fakeRelease) serve(t *testing.T) string {
	t.Helper()
	sum := sha256.Sum256(r.sumsFor)
	var sums strings.Builder
	for _, goos := range []string{"darwin", "linux"} {
		for _, arch := range []string{"amd64", "arm64"} {
			fmt.Fprintf(&sums, "%x  sop-mcp-server-%s-%s.gz\n", sum, goos, arch)
		}
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, req *http.Request) {
		switch {
		case strings.HasSuffix(req.URL.Path, "SHA256SUMS") && !r.noSums:
			w.Write([]byte(sums.String()))
		case strings.HasSuffix(req.URL.Path, ".gz"):
			w.Write(r.gz)
		default:
			http.NotFound(w, req)
		}
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv.URL
}

func runInstaller(t *testing.T, base, dest string, extraEnv ...string) (string, error) {
	t.Helper()
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		t.Skip("install.sh supports macOS and Linux")
	}
	if _, err := exec.LookPath("gzip"); err != nil {
		t.Skip("gzip not available")
	}
	cmd := exec.Command("sh", filepath.Join("..", "..", "scripts", "install.sh"))
	cmd.Env = append(os.Environ(),
		"JOLTRIN_BASE_URL="+base,
		"JOLTRIN_BIN_DIR="+dest,
		"JOLTRIN_NO_SETUP=1",
		"HOME="+t.TempDir(),
	)
	cmd.Env = append(cmd.Env, extraEnv...)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func TestInstallerInstallsAGoodRelease(t *testing.T) {
	base := newRelease(t, "#!/bin/sh\necho good\n").serve(t)
	dest := filepath.Join(t.TempDir(), "bin")
	out, err := runInstaller(t, base, dest)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	got, err := os.ReadFile(filepath.Join(dest, "sop-mcp-server"))
	if err != nil || !strings.Contains(string(got), "echo good") {
		t.Fatalf("binary not installed: %v %q", err, got)
	}
	if st, _ := os.Stat(filepath.Join(dest, "sop-mcp-server")); st.Mode()&0o100 == 0 {
		t.Error("installed binary is not executable")
	}
	// The pilot page installs this way, so the pilot command has to be here too.
	for _, want := range []string{" setup --apply\n", " setup --observe\n"} {
		if !strings.Contains(out, filepath.Join(dest, "sop-mcp-server")+want) {
			t.Errorf("the installer does not say how to run%s:\n%s", want, out)
		}
	}
}

// One 503 from the release host must not end the install.
func TestInstallerTriesAgainAfterAServerError(t *testing.T) {
	good, err := url.Parse(newRelease(t, "#!/bin/sh\necho good\n").serve(t))
	if err != nil {
		t.Fatal(err)
	}
	proxy := httputil.NewSingleHostReverseProxy(good)
	var seen sync.Map
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if _, again := seen.LoadOrStore(req.URL.Path, true); !again {
			http.Error(w, "busy", http.StatusServiceUnavailable)
			return
		}
		proxy.ServeHTTP(w, req)
	}))
	defer srv.Close()
	dest := filepath.Join(t.TempDir(), "bin")
	if out, err := runInstaller(t, srv.URL, dest); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if got, err := os.ReadFile(filepath.Join(dest, "sop-mcp-server")); err != nil || !strings.Contains(string(got), "echo good") {
		t.Errorf("binary not installed: %v %q", err, got)
	}
}

// A host that stays down ends the install with a plain message, after a few
// tries. A missing file is an answer and is asked for once.
func TestInstallerGivesUp(t *testing.T) {
	for status, tries := range map[int]int32{http.StatusServiceUnavailable: 3, http.StatusNotFound: 1} {
		var asked atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			asked.Add(1)
			w.WriteHeader(status)
		}))
		dest := filepath.Join(t.TempDir(), "bin")
		out, err := runInstaller(t, srv.URL, dest)
		srv.Close()
		if err == nil || !strings.Contains(out, "install: download failed from "+srv.URL) {
			t.Errorf("%d: err %v, output:\n%s", status, err, out)
		}
		if got := asked.Load(); got != tries {
			t.Errorf("%d: asked %d times, want %d", status, got, tries)
		}
		if _, err := os.Stat(dest); !os.IsNotExist(err) {
			t.Errorf("%d: something was installed", status)
		}
	}
}

func TestInstallerFailsClosed(t *testing.T) {
	good := newRelease(t, "#!/bin/sh\necho good\n")

	tampered := good
	tampered.gz = append([]byte{}, good.gz...)
	tampered.gz[len(tampered.gz)/2] ^= 0xff

	truncated := good
	truncated.gz = good.gz[:len(good.gz)/2]
	truncated.sumsFor = truncated.gz // checksum passes, unpacking must still fail

	cases := map[string]struct {
		rel  fakeRelease
		want string
	}{
		"checksum does not match": {tampered, "checksum does not match"},
		"truncated download":      {truncated, "could not unpack"},
		"no checksum file":        {fakeRelease{gz: good.gz, noSums: true}, "download failed"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			dest := filepath.Join(t.TempDir(), "bin")
			out, err := runInstaller(t, c.rel.serve(t), dest)
			if err == nil {
				t.Fatalf("installer succeeded:\n%s", out)
			}
			if !strings.Contains(out, "install: "+c.want) {
				t.Errorf("want message %q, got:\n%s", c.want, out)
			}
			if _, statErr := os.Stat(filepath.Join(dest, "sop-mcp-server")); statErr == nil {
				t.Error("a binary was installed after a failure")
			}
		})
	}
}

func TestFailedUpgradeKeepsTheWorkingBinary(t *testing.T) {
	dest := filepath.Join(t.TempDir(), "bin")
	if out, err := runInstaller(t, newRelease(t, "#!/bin/sh\necho v1\n").serve(t), dest); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	bad := newRelease(t, "#!/bin/sh\necho v2\n")
	bad.sumsFor = []byte("something else") // checksum will not match
	if _, err := runInstaller(t, bad.serve(t), dest); err == nil {
		t.Fatal("tampered upgrade succeeded")
	}
	got, err := os.ReadFile(filepath.Join(dest, "sop-mcp-server"))
	if err != nil || !strings.Contains(string(got), "echo v1") {
		t.Fatalf("working binary was lost: %v %q", err, got)
	}
}

func TestInstallerExplainsAnUnwritableFolder(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can write anywhere")
	}
	ro := t.TempDir()
	if err := os.Chmod(ro, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(ro, 0o755) })
	base := newRelease(t, "#!/bin/sh\necho good\n").serve(t)
	out, err := runInstaller(t, base, filepath.Join(ro, "bin"))
	if err == nil {
		t.Fatalf("installer wrote into a read-only folder:\n%s", out)
	}
	if !strings.Contains(out, "install: cannot write to") || !strings.Contains(out, "JOLTRIN_BIN_DIR") {
		t.Errorf("message does not say what to do:\n%s", out)
	}
}

// shim puts a fake command first on PATH. It fails when the last argument
// matches failOn and otherwise runs the real command.
func shim(t *testing.T, name, failOn string) string {
	t.Helper()
	real, err := exec.LookPath(name)
	if err != nil {
		t.Skip(name + " not found")
	}
	dir := t.TempDir()
	script := "#!/bin/sh\nfor last; do :; done\ncase \"$last\" in " + failOn + ") exit 1;; esac\nexec " + real + " \"$@\"\n"
	if err := os.WriteFile(filepath.Join(dir, name), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return "PATH=" + dir + string(os.PathListSeparator) + os.Getenv("PATH")
}

func TestInstallerStopsWhenTheFinalStepsFail(t *testing.T) {
	base := newRelease(t, "#!/bin/sh\necho new\n").serve(t)
	cases := map[string]struct{ cmd, failOn, want string }{
		"chmod fails":        {"chmod", "*.sop-mcp-server.new", "could not make the download executable"},
		"final rename fails": {"mv", "*/sop-mcp-server", "could not put the binary in place"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			dest := filepath.Join(t.TempDir(), "bin")
			out, err := runInstaller(t, base, dest, shim(t, c.cmd, c.failOn))
			if err == nil {
				t.Fatalf("installer reported success:\n%s", out)
			}
			if !strings.Contains(out, "install: "+c.want) || strings.Contains(out, "Installed ") {
				t.Errorf("want %q and no success line, got:\n%s", c.want, out)
			}
			for _, f := range []string{"sop-mcp-server", ".sop-mcp-server.new"} {
				if _, statErr := os.Stat(filepath.Join(dest, f)); statErr == nil {
					t.Errorf("%s was left behind", f)
				}
			}
		})
	}
}

// A machine with no agent CLI, like a Dockerfile, still gets a good install.
// Any other failure of setup still fails the installer.
func TestInstallerExitCodeAfterSetup(t *testing.T) {
	for _, c := range []struct {
		name, says string
		ok         bool
	}{
		{"no agent here", "No agent CLI found (looked for claude).", true},
		{"setup broke", "Claude Code  failed to register", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			release := newRelease(t, "#!/bin/sh\necho '"+c.says+"'\nexit 1\n")
			out, err := runInstaller(t, release.serve(t), t.TempDir(), "JOLTRIN_NO_SETUP=")
			if (err == nil) != c.ok || !strings.Contains(out, c.says) {
				t.Fatalf("err=%v, want success=%v\n%s", err, c.ok, out)
			}
		})
	}
}

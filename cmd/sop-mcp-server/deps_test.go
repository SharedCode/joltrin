package main

import (
	"go/build"
	"os/exec"
	"strings"
	"testing"
)

// The released binary is downloaded by every new user, so database clients it
// never uses must stay out of it.
func TestReleaseBuildLinksNoDatabaseClients(t *testing.T) {
	// TestMain changed the home folder. Without the real GOPATH, go downloads
	// every module into it again, as read-only folders that cannot be cleaned up.
	t.Setenv("GOPATH", build.Default.GOPATH)
	out, err := exec.Command("go", "list", "-tags", "joltrin_slim", "-deps", ".").CombinedOutput()
	if err != nil {
		t.Fatalf("go list: %v\n%s", err, out)
	}
	for _, dep := range strings.Fields(string(out)) {
		for _, heavy := range []string{"gocql/gocql", "redis/go-redis", "joltrin/adapters/"} {
			if strings.Contains(dep, heavy) {
				t.Errorf("release build links %s", dep)
			}
		}
	}
}

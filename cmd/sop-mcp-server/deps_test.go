package main

import (
	"os/exec"
	"strings"
	"testing"
)

// The released binary is downloaded by every new user, so database clients it
// never uses must stay out of it.
func TestReleaseBuildLinksNoDatabaseClients(t *testing.T) {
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

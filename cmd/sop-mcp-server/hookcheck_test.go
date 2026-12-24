package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestStatusNamesABrokenSettingsFile(t *testing.T) {
	env, home := testStatusEnv(t)
	p := filepath.Join(home, ".claude", "settings.json")
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("{broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, out := status(t, env); !strings.Contains(out, p+" is not valid JSON") {
		t.Errorf("the broken file is not named:\n%s", out)
	}
}

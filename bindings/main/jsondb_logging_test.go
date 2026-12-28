package main

import (
	"bytes"
	"fmt"
	"log/slog"
	"strings"
	"testing"
)

// Someone's key can be an email or a token. At the default level it must not reach the log.
func TestBtree_DefaultLogHasNoKeysOrValues(t *testing.T) {
	var out bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&out, nil)))
	defer slog.SetDefault(old)

	ctxID := CreateContextForTest()
	defer RemoveContextForTest(ctxID)
	dir := t.TempDir()
	dbID := ManageDatabaseForTest(ctxID, NewDatabase, "", fmt.Sprintf(`{"cache_type": 1, "stores_folders": ["%s"]}`, dir))
	transID := ManageDatabaseForTest(ctxID, BeginTransaction, dbID, fmt.Sprintf(`{"Mode": 1, "stores_folders": ["%s"]}`, dir))

	for _, plain := range []bool{true, false} {
		btreeID := ManageDatabaseForTest(ctxID, NewBtree, dbID, fmt.Sprintf(`{"name": "people_%v", "transaction_id": "%s", "is_primitive_key": %v}`, plain, transID, plain))
		action := fmt.Sprintf(`{"transaction_id": "%s", "btree_id": "%s"}`, transID, btreeID)
		key := `"ann@example.com"`
		if !plain {
			key = `{"email": "ann@example.com"}`
		}
		item := fmt.Sprintf(`{"items": [{"key": %s, "value": "her-secret"}]}`, key)
		if got := ManageBtreeForTest(ctxID, Add, action, item); got != "true" {
			t.Fatalf("plain key %v: Add = %q", plain, got)
		}
		if got := NavigateBtreeForTest(ctxID, Find, action, item); got != "true" {
			t.Fatalf("plain key %v: Find = %q", plain, got)
		}
	}
	ManageTransactionForTest(ctxID, Commit, transID)

	for _, private := range []string{"ann@example.com", "her-secret"} {
		if strings.Contains(out.String(), private) {
			t.Errorf("the log has %q:\n%s", private, out.String())
		}
	}
	if strings.Contains(out.String(), "level=INFO") {
		t.Errorf("normal use wrote to the log:\n%s", out.String())
	}
}

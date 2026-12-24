package pathsafety

import (
	"os"
	"path/filepath"
	"sync"
	"testing"
)

// Many callers create the same new file at once and every one must get it.
func TestOpenFileCreatedByManyAtOnce(t *testing.T) {
	for range 100 {
		file := filepath.Join(t.TempDir(), "new.log")
		var wg sync.WaitGroup
		for range 32 {
			wg.Go(func() {
				f, err := OpenFile(file, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
				if err != nil {
					t.Error(err)
					return
				}
				f.Close()
			})
		}
		wg.Wait()
	}
}

func TestOpenFileStillReportsAMissingFile(t *testing.T) {
	if _, err := OpenFile(filepath.Join(t.TempDir(), "none"), os.O_RDONLY, 0); !os.IsNotExist(err) {
		t.Errorf("got %v", err)
	}
}

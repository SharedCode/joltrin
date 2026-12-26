package main

import (
	"errors"
	"fmt"
	"os"
	"time"
)

var errLocked = errors.New("locked by another process")

// stateLockWait is how long a check waits for another one. A check takes
// milliseconds, so a longer wait means something is stuck.
var stateLockWait = 5 * time.Second

// lockState lets one process at a time read, decide and save the session files
// in dir. An agent can run several commands at once, and without this the last
// one to save wipes out what the others recorded. The system drops the lock when
// a process ends, so a crash cannot leave it behind.
func lockState(dir string) (unlock func(), err error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	for deadline := time.Now().Add(stateLockWait); ; time.Sleep(5 * time.Millisecond) {
		unlock, err := tryLock(dir)
		if !errors.Is(err, errLocked) {
			return unlock, err
		}
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("another Joltrin check has held %s for %s", dir, stateLockWait)
		}
	}
}

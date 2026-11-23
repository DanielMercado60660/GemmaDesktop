package execution

import (
	"fmt"
	"path/filepath"
	"sync"
	"testing"
)

// Dependency setup for one workspace and a command or setup for another share
// the state directory's cache parent and are not serialized against each
// other. Losing the race to create a shared missing component is not a
// failure: the winner's directory still passes the same real-directory checks.
func TestEnsureExecutionDirToleratesConcurrentCreation(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	const rounds, workers = 200, 8
	for round := range rounds {
		cache := filepath.Join(root, fmt.Sprintf("state-%d", round), "cache")
		start := make(chan struct{})
		errs := make(chan error, workers)
		var wg sync.WaitGroup
		for worker := range workers {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				errs <- ensureExecutionDir(filepath.Join(cache, fmt.Sprintf("workspace-%d", worker), "downloads"))
			}()
		}
		close(start)
		wg.Wait()
		close(errs)
		for e := range errs {
			if e != nil {
				t.Fatalf("round %d: concurrent private directory creation failed: %v", round, e)
			}
		}
	}
}

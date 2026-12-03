package git

import (
	"errors"
	"os"
	"os/signal"
	"sync"
)

// errInterrupted is a git read that an interrupt ended before it started.
var errInterrupted = errors.New("interrupted")

// heldIndex is one sweep-index file a git read has not dropped yet.
type heldIndex struct {
	path string
	drop func(string) error
}

var (
	heldMu      sync.Mutex
	heldIndexes []heldIndex
	// dying is set by the signal handler before it drops the copies.
	// Later reads create nothing and start no git command.
	dying   bool
	armOnce sync.Once
)

// armInterrupt arranges for an interrupt to drop every index copy through
// the same Drop a finished read uses. The process then dies from the
// signal, as it did when nothing caught it. A release deferred in the
// read does not run when the signal ends the process, which is how a
// copy used to stay behind.
func armInterrupt() {
	armOnce.Do(func() {
		ch := make(chan os.Signal, 4)
		signal.Notify(ch, os.Interrupt)
		go func() {
			<-ch
			dropHeldIndexes()
			signal.Stop(ch)
			resignalInterrupt()
		}()
	})
}

func interrupted() bool {
	heldMu.Lock()
	defer heldMu.Unlock()
	return dying
}

func releaseIndex(path string, drop func(string) error) {
	heldMu.Lock()
	defer heldMu.Unlock()
	if dying {
		return
	}
	var kept []heldIndex
	for _, h := range heldIndexes {
		if h.path != path {
			kept = append(kept, h)
		}
	}
	heldIndexes = kept
	if drop != nil {
		_ = drop(path)
	}
}

func dropHeldIndexes() {
	heldMu.Lock()
	defer heldMu.Unlock()
	dying = true
	pending := heldIndexes
	heldIndexes = nil
	for _, h := range pending {
		if h.drop != nil {
			_ = h.drop(h.path)
		}
	}
}

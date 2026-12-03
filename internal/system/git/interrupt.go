package git

import (
	"errors"
	"os"
	"os/exec"
	"os/signal"
	"sync"
	"time"
)

// errInterrupted is a git read that an interrupt ended before it started.
var errInterrupted = errors.New("interrupted")

// heldIndex is one sweep-index file a git read has not dropped yet.
type heldIndex struct {
	path string
	drop func(string) error
}

// liveGit is a git process this read started. An interrupt kills it
// before dropping the copy, so git cannot keep the file open or write
// the name again after the drop.
type liveGit struct {
	proc *os.Process
	done chan struct{}
}

var (
	heldMu      sync.Mutex
	heldIndexes []heldIndex
	live        []liveGit
	// dying is set by the signal handler before it stops git and drops
	// the copies. Later reads create nothing and start no git command.
	dying   bool
	armOnce sync.Once
)

// armInterrupt arranges for an interrupt to stop git and then drop every
// index copy through the same Drop a finished read uses. The process then
// dies from the signal, as it did when nothing caught it. A release
// deferred in the read does not run when the signal ends the process.
func armInterrupt() {
	armOnce.Do(func() {
		ch := make(chan os.Signal, 4)
		signal.Notify(ch, os.Interrupt)
		go func() {
			<-ch
			stopAndDrop()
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

// watchCommand starts cmd and remembers it until commandDone. The start
// holds the same lock as the signal handler, so an interrupt either sees
// this process or starts no new one.
func watchCommand(cmd *exec.Cmd) (chan struct{}, error) {
	heldMu.Lock()
	defer heldMu.Unlock()
	if dying {
		return nil, errInterrupted
	}
	arrangeCommand(cmd)
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	done := make(chan struct{})
	live = append(live, liveGit{proc: cmd.Process, done: done})
	return done, nil
}

// commandDone reports that Wait has returned, so the process has exited
// and released the copy.
func commandDone(done chan struct{}) {
	close(done)
	heldMu.Lock()
	defer heldMu.Unlock()
	var kept []liveGit
	for _, g := range live {
		if g.done != done {
			kept = append(kept, g)
		}
	}
	live = kept
}

func stopAndDrop() {
	heldMu.Lock()
	dying = true
	pending := append([]heldIndex(nil), heldIndexes...)
	heldIndexes = nil
	procs := append([]liveGit(nil), live...)
	heldMu.Unlock()

	for _, g := range procs {
		stopGit(g.proc)
	}
	for _, g := range procs {
		if g.done == nil {
			continue
		}
		select {
		case <-g.done:
		case <-time.After(2 * time.Second):
		}
	}
	for _, h := range pending {
		dropCopy(h)
	}
}

// dropCopy removes the copy and the lock file git writes beside it.
// Both go through Drop. A sharing violation is retried: git has already
// been stopped, and the name must not remain.
func dropCopy(h heldIndex) {
	if h.drop == nil || h.path == "" {
		return
	}
	for range 20 {
		err := h.drop(h.path)
		lock := h.drop(h.path + ".lock")
		if err == nil && lock == nil {
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
}

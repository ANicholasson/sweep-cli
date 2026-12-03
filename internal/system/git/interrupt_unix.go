//go:build unix

package git

import (
	"os"
	"os/signal"
	"syscall"
	"time"
)

// resignalInterrupt ends the process with SIGINT. A shell reports that
// as status 130. Reset restores the default, which is to die from the
// signal, and the following kill delivers it.
func resignalInterrupt() {
	signal.Reset(os.Interrupt)
	_ = syscall.Kill(os.Getpid(), syscall.SIGINT)
	time.Sleep(time.Second)
	os.Exit(130)
}

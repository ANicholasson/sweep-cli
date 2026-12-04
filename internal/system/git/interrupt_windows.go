//go:build windows

package git

import (
	"os"
	"os/exec"
)

func arrangeCommand(*exec.Cmd) {}

func stopGit(p *os.Process) {
	if p == nil {
		return
	}
	_ = p.Kill()
}

// resignalInterrupt ends the process after the copies are dropped. The
// console event that raised the interrupt is already consumed.
func resignalInterrupt() {
	os.Exit(2)
}

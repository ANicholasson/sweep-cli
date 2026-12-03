//go:build unix

package git

import (
	"os"
	"os/exec"
	"os/signal"
	"syscall"
	"time"
)

// arrangeCommand starts git in its own process group so an interrupt can
// stop git and every process it started, and still leave sweep to drop
// the copy.
func arrangeCommand(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

func stopGit(p *os.Process) {
	if p == nil {
		return
	}
	_ = syscall.Kill(-p.Pid, syscall.SIGKILL)
	_ = p.Kill()
}

// resignalInterrupt ends the process with SIGINT. A shell reports that
// as status 130. Reset restores the default, which is to die from the
// signal, and the following kill delivers it.
func resignalInterrupt() {
	signal.Reset(os.Interrupt)
	_ = syscall.Kill(os.Getpid(), syscall.SIGINT)
	time.Sleep(time.Second)
	os.Exit(130)
}

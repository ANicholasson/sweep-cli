//go:build unix

package git

import (
	"os"
	"os/exec"
	"syscall"
)

// ownGroup starts the command in its own process group and ends that group
// when the time limit passes. Killing only the program would leave a child
// that inherited its output pipes.
func ownGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	stopCommand(cmd)
}

// stopCommand ends the git process when the time limit passes. The process
// was started in its own group, so this also ends a child that inherited
// its output pipes.
func stopCommand(cmd *exec.Cmd) {
	cmd.Cancel = func() error {
		if cmd.Process == nil {
			return os.ErrProcessDone
		}
		err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		if err == nil {
			return nil
		}
		if err == syscall.ESRCH {
			return os.ErrProcessDone
		}
		return cmd.Process.Kill()
	}
}

//go:build windows

package git

import (
	"os"
	"os/exec"
)

// ownGroup ends the process when the time limit passes. Windows has no
// process group to signal.
func ownGroup(cmd *exec.Cmd) {
	stopCommand(cmd)
}

// stopCommand ends the git process when the time limit passes. Windows has
// no process group to signal. The time limit still closes the output pipes
// after answerPipeWait, so a child left holding them cannot hold the read open.
func stopCommand(cmd *exec.Cmd) {
	cmd.Cancel = func() error {
		if cmd.Process == nil {
			return os.ErrProcessDone
		}
		return cmd.Process.Kill()
	}
}

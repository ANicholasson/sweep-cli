//go:build windows

package git

import "os"

// resignalInterrupt ends the process after the copies are dropped. The
// console event that raised the interrupt is already consumed.
func resignalInterrupt() {
	os.Exit(2)
}

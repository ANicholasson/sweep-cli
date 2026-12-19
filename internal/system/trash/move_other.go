//go:build !linux && !darwin && !windows

package trash

import (
	"github.com/ANicholasson/sweep-cli/internal/domain"
	"github.com/ANicholasson/sweep-cli/internal/domain/clean"
	"github.com/ANicholasson/sweep-cli/internal/domain/scan"
)

// Mover refuses every move. This operating system has no trash adapter yet,
// so the directory a Linux, macOS or Windows Mover would use is not kept.
type Mover struct{}

// Open refuses. This operating system has no trash adapter yet, so a Clean
// removes nothing.
func Open() (Mover, error) {
	return Mover{}, ErrUnavailable
}

// In refuses. This operating system has no trash adapter yet.
func In(string) Mover { return Mover{} }

// Move refuses. The path is not removed.
func (Mover) Move(string, string) error { return ErrUnavailable }

// Restore refuses. There is no trash to restore from.
func (Mover) Restore(string, string) error { return ErrUnavailable }

func (Mover) Delete(string, string) error { return ErrUnavailable }

func (Mover) RenameAside(string, string) (string, error) { return "", ErrUnavailable }

func (Mover) MoveBack(string, string, string) error { return ErrUnavailable }

func (Mover) MoveAs(string, string, string) error { return ErrUnavailable }

func (Mover) Release(string, string, scan.FileID) error { return ErrUnavailable }

func (Mover) Records(string) ([]domain.Leftover, error) { return nil, nil }

func (Mover) PutBack(string, domain.Leftover) (clean.PutResult, error) {
	return 0, ErrUnavailable
}

func (Mover) Clear(string, string) error { return ErrUnavailable }

// Read lists leftover records. This operating system has none.
func Read([]string) ([]domain.Leftover, error) { return nil, nil }

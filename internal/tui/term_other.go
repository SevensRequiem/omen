//go:build !linux

package tui

import (
	"errors"
	"os"
)

func Supported(_, _ *os.File) bool { return false }

func Run(_, _ *os.File, _ Caster, _ []string) error {
	return errors.New("tui: only on Linux for now")
}

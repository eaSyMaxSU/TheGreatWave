//go:build !windows

package cli

import (
	"errors"
	"io"
	"path/filepath"
	"syscall"
)

func pathsEqual(left, right string) bool {
	return filepath.Clean(left) == filepath.Clean(right)
}

func isBrokenPipe(err error) bool {
	return errors.Is(err, io.ErrClosedPipe) || errors.Is(err, syscall.EPIPE)
}

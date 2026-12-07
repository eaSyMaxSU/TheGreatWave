//go:build !windows

package cli

import (
	"errors"
	"io"
	"os/signal"
	"path/filepath"
	"syscall"
)

func ignoreSIGPIPE() {
	signal.Ignore(syscall.SIGPIPE)
}

func pathsEqual(left, right string) bool {
	return filepath.Clean(left) == filepath.Clean(right)
}

func isBrokenPipe(err error) bool {
	return errors.Is(err, io.ErrClosedPipe) || errors.Is(err, syscall.EPIPE)
}

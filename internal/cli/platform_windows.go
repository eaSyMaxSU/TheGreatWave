//go:build windows

package cli

import (
	"errors"
	"io"
	"path/filepath"
	"strings"
	"syscall"
)

const (
	errBrokenPipe syscall.Errno = 109 // ERROR_BROKEN_PIPE
	errNoData     syscall.Errno = 232 // ERROR_NO_DATA
)

func pathsEqual(left, right string) bool {
	return strings.EqualFold(filepath.Clean(left), filepath.Clean(right))
}

func isBrokenPipe(err error) bool {
	if errors.Is(err, io.ErrClosedPipe) || errors.Is(err, syscall.EPIPE) {
		return true
	}
	var errno syscall.Errno
	if errors.As(err, &errno) {
		return errno == errBrokenPipe || errno == errNoData
	}
	return false
}

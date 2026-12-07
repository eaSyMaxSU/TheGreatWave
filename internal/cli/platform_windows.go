//go:build windows

package cli

import (
	"errors"
	"io"
	"path/filepath"
	"syscall"
	"unicode"
	"unicode/utf8"
)

const (
	errBrokenPipe syscall.Errno = 109 // ERROR_BROKEN_PIPE
	errNoData     syscall.Errno = 232 // ERROR_NO_DATA
)

func ignoreSIGPIPE() {}

// pathsEqual compares cleaned Windows paths using Win32 CompareStringOrdinal /
// NTFS $UpCase semantics (BMP 1:1 uppercase without Kelvin/long-s folding or
// supplementary-plane folding) without cgo or unsafe.
func pathsEqual(left, right string) bool {
	a := filepath.Clean(left)
	b := filepath.Clean(right)
	for len(a) > 0 && len(b) > 0 {
		ra, sa := utf8.DecodeRuneInString(a)
		rb, sb := utf8.DecodeRuneInString(b)
		if ra != rb && winUpperRune(ra) != winUpperRune(rb) {
			return false
		}
		a = a[sa:]
		b = b[sb:]
	}
	return len(a) == 0 && len(b) == 0
}

func winUpperRune(r rune) rune {
	if r < utf8.RuneSelf {
		if r >= 'a' && r <= 'z' {
			return r - ('a' - 'A')
		}
		return r
	}
	if r >= 0x10000 || r == '\u017F' || r == '\u212A' {
		return r
	}
	return unicode.ToUpper(r)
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

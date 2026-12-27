// Package errs provides structured parse and render errors with byte offsets.
package errs

import (
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Error describes a failure at a byte offset in the input source.
type Error struct {
	Offset  int
	Message string
	Code    string
	Hint    string
}

// With attaches a stable classification without changing the displayed error.
func (e *Error) With(code, hint string) *Error {
	e.Code, e.Hint = code, hint
	return e
}

// Position translates a zero-based byte offset to a one-based Unicode position.
func Position(source string, offset int) (line, column int) {
	prefix := source[:min(max(offset, 0), len(source))]
	start := strings.LastIndexByte(prefix, '\n') + 1
	return strings.Count(prefix, "\n") + 1, utf8.RuneCountInString(prefix[start:]) + 1
}

// New constructs a structured *Error at the given byte offset.
func New(offset int, message string) *Error {
	return &Error{Offset: offset, Message: message}
}

// Errorf constructs a structured *Error with a formatted message.
func Errorf(offset int, format string, args ...any) *Error {
	return &Error{Offset: offset, Message: fmt.Sprintf(format, args...)}
}

// Error formats the message and byte offset to match the Rust tgw::Error Display output.
func (e *Error) Error() string {
	if e == nil {
		return "<nil>"
	}
	return e.Message + " at byte " + strconv.Itoa(e.Offset)
}

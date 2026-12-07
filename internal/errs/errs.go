// Package errs provides structured parse and render errors with byte offsets.
package errs

import (
	"fmt"
	"strconv"
)

// Error describes a failure at a byte offset in the input source.
type Error struct {
	Offset  int
	Message string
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

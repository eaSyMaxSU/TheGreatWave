package errs

import "testing"

func TestErrorFormatting(t *testing.T) {
	err := New(42, "unexpected token")
	if got, want := err.Error(), "unexpected token at byte 42"; got != want {
		t.Fatalf("Error() = %q, want %q", got, want)
	}

	err2 := Errorf(7, "bad value %d", 9)
	if got, want := err2.Error(), "bad value 9 at byte 7"; got != want {
		t.Fatalf("Error() = %q, want %q", got, want)
	}

	var nilErr *Error
	if got := nilErr.Error(); got != "<nil>" {
		t.Fatalf("nil Error() = %q, want %q", got, "<nil>")
	}
}

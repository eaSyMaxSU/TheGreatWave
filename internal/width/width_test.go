package width

import (
	"math"
	"testing"
)

func TestLatinMetricsAreProportionalAndScaleWithFontSize(t *testing.T) {
	clock := TextWidth("clock", 12.0)
	if !(clock >= 27.0 && clock < 34.0) {
		t.Fatalf("TextWidth(clock, 12) = %v, want in [27, 34)", clock)
	}
	if TextWidth("WWWW", 12.0) <= 3.0*TextWidth("iiii", 12.0) {
		t.Fatalf("expected WWWW > 3*iiii")
	}
	if got := TextWidth("clock", 24.0); got != clock*2.0 {
		t.Fatalf("TextWidth(clock, 24) = %v, want %v", got, clock*2.0)
	}
	if got := TextWidth("", 12.0); got != 0.0 {
		t.Fatalf("TextWidth('', 12) = %v, want 0", got)
	}
}

func TestCombiningMarksDoNotAddPhantomCharacters(t *testing.T) {
	if got, want := TextWidth("é", 12.0), TextWidth("e\u0301", 12.0); got != want {
		t.Fatalf("é (%v) != e+combining (%v)", got, want)
	}
	if got, want := TextWidth("a", 12.0), TextWidth("a\u0301\u0323", 12.0); got != want {
		t.Fatalf("a (%v) != a+marks (%v)", got, want)
	}
	if got, want := TextWidth("ab", 12.0), TextWidth("a\u200bb", 12.0); got != want {
		t.Fatalf("ab (%v) != a+zwsp+b (%v)", got, want)
	}
	if got := TextWidth("时钟", 12.0); got < 24.0 {
		t.Fatalf("TextWidth(时钟, 12) = %v, want >= 24.0", got)
	}
}

func TestEmojiSequencesUseOneClusterWidth(t *testing.T) {
	woman := TextWidth("👩", 12.0)
	if got := TextWidth("👩‍💻", 12.0); got != woman {
		t.Fatalf("ZWJ emoji = %v, want %v", got, woman)
	}
	if got := TextWidth("👩🏽", 12.0); got != woman {
		t.Fatalf("skin tone emoji = %v, want %v", got, woman)
	}
	if got := TextWidth("🇨🇳", 12.0); got != woman {
		t.Fatalf("flag pair = %v, want %v", got, woman)
	}
	if got := TextWidth("🇨🇳🇺🇸", 12.0); got != 2.0*woman {
		t.Fatalf("two flags = %v, want %v", got, 2.0*woman)
	}
	if TextWidth("1️⃣", 12.0) <= TextWidth("1", 12.0) {
		t.Fatalf("expected keycap sequence wider than '1'")
	}
}

func TestInvalidSizesUseFiniteDefault(t *testing.T) {
	want := TextWidth("clock", 12.0)
	for _, size := range []float64{math.NaN(), math.Inf(1), math.Inf(-1), -1.0, 0.0} {
		if got := TextWidth("clock", size); got != want {
			t.Fatalf("TextWidth(clock, %v) = %v, want %v", size, got, want)
		}
	}
}

func TestSpecialSpacesZeroWidthAndBoundaries(t *testing.T) {
	// Zero-width BOM and soft hyphen contribute 0 advance.
	if got := TextWidth("\ufeff\u00ad", 12.0); got != 0.0 {
		t.Fatalf("zero-width chars = %v, want 0", got)
	}
	// Special Unicode spaces match exact table values and IEEE-754 order.
	cases := []struct {
		s string
		w uint64
	}{
		{"\t", 278},
		{"\u2000", 500},
		{"\u2001", 1000},
		{"\u2004", 333},
		{"\u2005", 250},
		{"\u2006", 167},
		{"\u2007", 640},
		{"\u2008", 278},
		{"\u2009", 200},
		{"\u200a", 100},
		{"\u202f", 200},
		{"\u3000", 1000},
		{"0", 640},
		{"\u024f", 510},  // last entry in widths table (591)
		{"\u0250", 1000}, // first entry past widths table (592)
	}
	for _, tc := range cases {
		want := float64(tc.w) * 12.0 * 1.08 / 1000.0
		if got := TextWidth(tc.s, 12.0); got != want {
			t.Errorf("TextWidth(%q, 12) = %v, want %v", tc.s, got, want)
		}
	}
}

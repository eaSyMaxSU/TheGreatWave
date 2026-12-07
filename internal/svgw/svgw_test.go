package svgw

import (
	"bytes"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestIntegerWriterHandlesFullSignedRange(t *testing.T) {
	for _, n := range []int64{math.MinInt64, math.MinInt64 + 1, -1, 0, 1, 42, 9999, 10000, math.MaxInt64} {
		got := string(AppendI64(nil, n))
		want := strconv.FormatInt(n, 10)
		if got != want {
			t.Fatalf("AppendI64(%d) = %q, want %q", n, got, want)
		}
	}
	for _, u := range []uint64{0, 9, 10, 99, 100, 999, 1000, 9999, 10000, 99999, 100000, 999999, 1000000, math.MaxUint64} {
		got := string(AppendU64(nil, u))
		want := strconv.FormatUint(u, 10)
		if got != want {
			t.Fatalf("AppendU64(%d) = %q, want %q", u, got, want)
		}
	}
}

func TestCoordinatesKeepSubpixelPrecisionAndLargeFiniteValues(t *testing.T) {
	cases := []struct {
		value float64
		want  string
	}{
		{0.0, "0"},
		{math.Copysign(0, -1), "0"},
		{-0.0001, "0"},
		{0.0005, "0.001"},
		{-0.0005, "-0.001"},
		{0.000499999, "0"},
		{math.Nextafter(0.5, 0) / 1000.0, "0"},
		{0.005, "0.005"},
		{-0.125, "-0.125"},
		{10.01, "10.01"},
		{10.1, "10.1"},
		{0.9999, "1"},
		{-0.9999, "-1"},
		{42.0, "42"},
		{-42.0, "-42"},
		{9e12, "9000000000000"},
		{-9e12, "-9000000000000"},
		{9e12 + 1, "9000000000001"},
		{1e15, "1000000000000000"},
		{math.Inf(1), "0"},
		{math.Inf(-1), "0"},
		{math.NaN(), "0"},
	}
	for _, tc := range cases {
		got := string(AppendF64(nil, tc.value))
		if got != tc.want {
			t.Fatalf("AppendF64(%v) = %q, want %q", tc.value, got, tc.want)
		}
	}
	for _, big := range []float64{1e100, -1e100, math.MaxFloat64} {
		got := string(AppendF64(nil, big))
		parsed, err := strconv.ParseFloat(got, 64)
		if err != nil || parsed != big {
			t.Fatalf("AppendF64(%v) = %q (parsed=%v, err=%v)", big, got, parsed, err)
		}
	}
}

func TestEscapingProducesValidXMLAndPreservesUnicode(t *testing.T) {
	input := "<>&\"'\x00\x08\ufffe\uffff\n\r\t 时钟 🌊"
	got := string(AppendEsc(nil, input))
	want := "&lt;&gt;&amp;&quot;&apos;\ufffd\ufffd\ufffd\ufffd&#10;&#13;&#9; 时钟 🌊"
	if got != want {
		t.Fatalf("AppendEsc() = %q, want %q", got, want)
	}
}

func TestEscapingReplacesInvalidUTF8WithReplacementChar(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{"lone_ff", "a\xffb", "a\ufffdb"},
		{"lone_continuation", "\x80", "\ufffd"},
		{"truncated_2byte", "hi\xc3", "hi\ufffd"},
		{"truncated_3byte", "hi\xe2\x82!", "hi\ufffd\ufffd!"},
		{"overlong_slash", "\xc0\xaf", "\ufffd\ufffd"},
		{"valid_ufffd_preserved", "ok\ufffdok", "ok\ufffdok"},
		{"valid_utf8_plus_invalid", "时钟\xff🌊", "时钟\ufffd🌊"},
	}
	for _, tc := range cases {
		got := string(AppendEsc(nil, tc.in))
		if got != tc.want {
			t.Errorf("%s: AppendEsc(%x) = %q, want %q", tc.name, tc.in, got, tc.want)
		}
	}
}

func TestPrettyPrintingVerticalTabNotASCIIWhitespace(t *testing.T) {
	// Rust u8::is_ascii_whitespace excludes 0x0B (\v), so <text\v> is not
	// recognized as a preserved <text> tag.
	src := []byte("<svg><text\v><g/></text\v></svg>")
	got := string(Prettify(src, 2))
	want := "<svg>\n  <text\v>\n    <g/>\n  </text\v>\n</svg>\n"
	if got != want {
		t.Fatalf("Prettify(\\v) = %q, want %q", got, want)
	}
}

func TestScopeHasherBoundaryChunking(t *testing.T) {
	for _, size := range []int{0, 1, 7, 31, 32, 33, 63, 64, 65, 130} {
		data := make([]byte, size)
		for i := range data {
			data[i] = byte(i*31 + 7)
		}
		hFull := NewScopeHasher()
		hFull.Update(data)
		want := hFull.Finish()

		for _, chunk := range []int{1, 3, 15, 32, 33} {
			hSplit := NewScopeHasher()
			for pos := 0; pos < len(data); pos += chunk {
				end := pos + chunk
				if end > len(data) {
					end = len(data)
				}
				hSplit.Update(data[pos:end])
			}
			if got := hSplit.Finish(); got != want {
				t.Fatalf("size=%d chunk=%d: got %q, want %q", size, chunk, got, want)
			}
		}
	}
}

func TestPrettyPrintingPreservesSVGTextAndMixedContent(t *testing.T) {
	src := []byte(`<svg><g><text xml:space="preserve"> A <tspan>B</tspan> C </text><text>next</text></g><style>text{fill:red}</style></svg>`)
	got := string(Prettify(src, 2))
	want := "<svg>\n  <g>\n    <text xml:space=\"preserve\"> A <tspan>B</tspan> C </text>\n    <text>next</text>\n  </g>\n  <style>text{fill:red}</style>\n</svg>\n"
	if got != want {
		t.Fatalf("Prettify() = %q, want %q", got, want)
	}
}

func TestPrettyPrintingHandlesQuotesCommentsAndDeclarations(t *testing.T) {
	src := []byte(`<?xml version="1.0"?><svg><!-- > --><path data-label="a>b"/><text><![CDATA[a>b]]></text></svg>`)
	got := string(Prettify(src, 2))
	want := "<?xml version=\"1.0\"?>\n<svg>\n  <!-- > -->\n  <path data-label=\"a>b\"/>\n  <text><![CDATA[a>b]]></text>\n</svg>\n"
	if got != want {
		t.Fatalf("Prettify() = %q, want %q", got, want)
	}
}

func TestScopeHasherAndScopeFixedIDs(t *testing.T) {
	doc := []byte(`<svg aria-labelledby="diagram-title"><title id="diagram-title">t</title><clipPath id="plot-clip"/></svg>`)
	off0 := bytes.Index(doc, []byte(`aria-labelledby="diagram-title"`)) + len(`aria-labelledby="`)
	off1 := bytes.Index(doc, []byte(`id="diagram-title"`)) + len(`id="`)
	off2 := bytes.Index(doc, []byte(`plot-clip`))

	// Streaming update in chunks must match one-shot update.
	h1 := NewScopeHasher()
	h1.Update(doc)
	p1 := h1.Finish()

	h2 := NewScopeHasher()
	h2.Update(doc[:7])
	h2.Update(doc[7:45])
	h2.Update(doc[45:])
	p2 := h2.Finish()
	if p1 != p2 {
		t.Fatalf("streaming hash %q != one-shot %q", p1, p2)
	}

	scoped := ScopeFixedIDs(append([]byte(nil), doc...), []int{off0, off1, off2})
	prefix := string(p1[:])
	want := `<svg aria-labelledby="` + prefix + `diagram-title"><title id="` + prefix + `diagram-title">t</title><clipPath id="` + prefix + `plot-clip"/></svg>`
	if string(scoped) != want {
		t.Fatalf("ScopeFixedIDs() = %q, want %q", scoped, want)
	}
}

func TestScopeHasherMatchesRustGolden(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "tests", "fixtures", "asm.svg"))
	if err != nil {
		t.Fatalf("read asm.svg: %v", err)
	}
	const goldenPrefix = "tgw-a678f7b252444280-"
	unscoped := strings.ReplaceAll(string(data), goldenPrefix, "")
	h := NewScopeHasher()
	h.Update([]byte(unscoped))
	got := h.Finish()
	if string(got[:]) != goldenPrefix {
		t.Fatalf("ScopeHasher on asm.svg = %q, want %q", string(got[:]), goldenPrefix)
	}
}

package scan

import (
	"math"
	"strings"
	"testing"
)

func TestStripBOMAndFirstCodeLine(t *testing.T) {
	norm, base := StripBOM("\ufeff@gtl\nnot a -> y\n")
	if base != 3 || norm != "@gtl\nnot a -> y\n" {
		t.Fatalf("StripBOM = (%q, %d)", norm, base)
	}
	norm2, base2 := StripBOM("clk: p...")
	if base2 != 0 || norm2 != "clk: p..." {
		t.Fatalf("StripBOM plain = (%q, %d)", norm2, base2)
	}

	line, ok := FirstCodeLine("# comment\n   \n  @hls # header\n0:\n")
	if !ok || line != "@hls" {
		t.Fatalf("FirstCodeLine = (%q, %v), want (@hls, true)", line, ok)
	}
	line2, ok2 := FirstCodeLine("# only comments\n\n")
	if ok2 || line2 != "" {
		t.Fatalf("FirstCodeLine comments-only = (%q, %v)", line2, ok2)
	}
	line3, ok3 := FirstCodeLine("  clk: p...\n")
	if !ok3 || !strings.HasPrefix(line3, "clk:") {
		t.Fatalf("FirstCodeLine wave = (%q, %v)", line3, ok3)
	}
}

func TestSplitCommentAndRawLines(t *testing.T) {
	code, comment, has, err := SplitComment(`data: 2 => "a # b" # trailing`+"\n", 0)
	if err != nil || !has || comment != "trailing" || strings.TrimSpace(code) != `data: 2 => "a # b"` {
		t.Fatalf("SplitComment = (%q, %q, %v, %v)", code, comment, has, err)
	}

	_, _, _, err = SplitComment(`"unterminated`+"\n", 10)
	if err == nil || err.Offset != 23 {
		t.Fatalf("expected unterminated error at 23, got %v", err)
	}

	src := "# top\n  \n  a: 1 # inline\n# tail\n"
	lines, err := RawLines(src)
	if err != nil {
		t.Fatalf("RawLines err: %v", err)
	}
	if len(lines) != 2 {
		t.Fatalf("RawLines len = %d, want 2", len(lines))
	}
	if lines[0].Indent != 2 || lines[0].Text != "a: 1" || lines[0].At != 11 {
		t.Fatalf("lines[0] = %+v", lines[0])
	}
	if len(lines[0].Leading) != 1 || lines[0].Leading[0] != "top" || !lines[0].HasTrailing || lines[0].Trailing != "inline" {
		t.Fatalf("lines[0] comments = %+v", lines[0])
	}
	if lines[1].Text != "" || len(lines[1].Leading) != 1 || lines[1].Leading[0] != "tail" {
		t.Fatalf("lines[1] = %+v", lines[1])
	}
}

func TestTokensAndEscapes(t *testing.T) {
	toks, err := Tokens(`head "hello #world; =>" 'two\nlines' "\uD83C\uDF0A" 42`, 0)
	if err != nil {
		t.Fatalf("Tokens err: %v", err)
	}
	if len(toks) != 5 {
		t.Fatalf("len(toks) = %d, want 5", len(toks))
	}
	if toks[0].Quoted || toks[0].Text != "head" {
		t.Fatalf("toks[0] = %+v", toks[0])
	}
	if !toks[1].Quoted || toks[1].Text != "hello #world; =>" {
		t.Fatalf("toks[1] = %+v", toks[1])
	}
	if !toks[2].Quoted || toks[2].Text != "two\nlines" {
		t.Fatalf("toks[2] = %+v", toks[2])
	}
	if !toks[3].Quoted || toks[3].Text != "🌊" {
		t.Fatalf("toks[3] = %+v", toks[3])
	}
	if toks[4].Quoted || toks[4].Text != "42" {
		t.Fatalf("toks[4] = %+v", toks[4])
	}

	for _, bad := range []string{`"oops`, `"a"b`, `"\u123"`, `"\uD83C"`, `"\uD83C\u0041"`, `"\q"`} {
		if _, err := Tokens(bad, 5); err == nil {
			t.Fatalf("expected error for %s", bad)
		}
	}
}

func TestNodeSlotsAndParseEdge(t *testing.T) {
	slots, serr := NodeSlots("..[setup].[hold]a")
	if serr != nil {
		t.Fatalf("NodeSlots err: %+v", serr)
	}
	if len(slots) != 6 || !slots[0].Skip || !slots[1].Skip || slots[2].Name != "setup" || !slots[3].Skip || slots[4].Name != "hold" || slots[5].Name != "a" {
		t.Fatalf("unexpected slots: %+v", slots)
	}
	if _, serr := NodeSlots(".[open"); serr == nil || serr.Rel != 1 {
		t.Fatalf("expected unclosed '[' at rel 1, got %+v", serr)
	}
	if _, serr := NodeSlots(".[]"); serr == nil {
		t.Fatalf("expected empty node name error")
	}
	if _, serr := NodeSlots(".[bad-name]"); serr == nil {
		t.Fatalf("expected invalid node name error")
	}
	if _, serr := NodeSlots("a]"); serr == nil || serr.Rel != 1 {
		t.Fatalf("expected unexpected ']' at rel 1, got %+v", serr)
	}

	edge, err := ParseEdge(`setup~>hold "tSU"`, 12)
	if err != nil {
		t.Fatalf("ParseEdge err: %v", err)
	}
	if edge.From != "setup" || edge.Shape != "~>" || edge.To != "hold" || edge.Label != "tSU" || edge.Offset != 12 {
		t.Fatalf("edge = %+v", edge)
	}
	edge2, err := ParseEdge(`ab`, 0)
	if err != nil || edge2.From != "a" || edge2.Shape != "" || edge2.To != "b" {
		t.Fatalf("2-char edge = %+v, err=%v", edge2, err)
	}
	if _, err := ParseEdge(`a-bad-b`, 0); err == nil {
		t.Fatalf("expected unknown connector error")
	}
}

func TestNumberValidation(t *testing.T) {
	if v, err := Number("0.25", 0, -1e15, 1e15); err != nil || v != 0.25 {
		t.Fatalf("Number(0.25) = (%v, %v)", v, err)
	}
	for _, bad := range []string{"", "NaN", "inf", "1_000", "0x1p2", "101"} {
		if _, err := Number(bad, 3, 1, 100); err == nil {
			t.Fatalf("expected Number(%q) error", bad)
		}
	}
	if _, err := Number("1e308", 0, -math.MaxFloat64, math.MaxFloat64); err != nil {
		t.Fatalf("expected 1e308 valid, got %v", err)
	}
	// Subnormal underflow matches Rust f64::from_str (returns 0.0, not error).
	if v, err := Number("1e-500", 0, -1, 1); err != nil || v != 0 {
		t.Fatalf("Number(1e-500) = (%v, %v), want (0, nil)", v, err)
	}
	if v, err := Number("-1e-500", 0, -1, 1); err != nil || v != 0 {
		t.Fatalf("Number(-1e-500) = (%v, %v), want (0, nil)", v, err)
	}
	if _, err := Number("1e500", 0, -math.MaxFloat64, math.MaxFloat64); err == nil {
		t.Fatalf("expected overflow 1e500 to fail")
	}
	// Range error message must use decimal (not scientific) notation matching Rust Display.
	if _, err := Number("bad", 0, -1e15, 1e15); err == nil ||
		err.Message != "expected a finite number between -1000000000000000 and 1000000000000000" {
		t.Fatalf("unexpected 1e15 range error: %v", err)
	}
	if _, err := Number("bad", 0, 0, 1e6); err == nil ||
		err.Message != "expected a finite number between 0 and 1000000" {
		t.Fatalf("unexpected 1e6 range error: %v", err)
	}
}

func TestTokensVerticalTabAndUnescapedQuotedZeroAlloc(t *testing.T) {
	// Rust u8::is_ascii_whitespace excludes \v (0x0B), so a\vb stays one token.
	toks, err := Tokens("a\vb \"plain\" \"esc\\n\"", 0)
	if err != nil {
		t.Fatalf("Tokens err: %v", err)
	}
	if len(toks) != 3 || toks[0].Text != "a\vb" || toks[0].Quoted {
		t.Fatalf("toks[0] = %+v, want unquoted a\\vb", toks)
	}
	if toks[1].Text != "plain" || !toks[1].Quoted {
		t.Fatalf("toks[1] = %+v", toks[1])
	}
	if toks[2].Text != "esc\n" || !toks[2].Quoted {
		t.Fatalf("toks[2] = %+v", toks[2])
	}
	// Quoted string followed directly by \v is not separated by ASCII whitespace.
	if _, err := Tokens("\"a\"\vb", 0); err == nil {
		t.Fatalf("expected error for quoted token followed by \\v")
	}

	// Text() unwraps single quoted string with trailing whitespace and rejects multiple strings.
	got, err := Text(`"hello world"  `, 0)
	if err != nil || got != "hello world" {
		t.Fatalf("Text single = (%q, %v)", got, err)
	}
	if _, err := Text(`"a" "b"`, 4); err == nil || err.Offset != 4 {
		t.Fatalf("Text multiple expected err at 4, got %v", err)
	}
	if got, err := Text(`plain`, 0); err != nil || got != "plain" {
		t.Fatalf("Text plain = (%q, %v)", got, err)
	}
	allocs := testing.AllocsPerRun(50, func() {
		v, err := Text(`"no-escapes"`, 0)
		if err != nil || v != "no-escapes" {
			t.Fatalf("unexpected Text result: %q, %v", v, err)
		}
	})
	if allocs != 0 {
		t.Fatalf("Text unescaped quoted string took %.0f allocs, want 0", allocs)
	}
}

func TestSplitCommentSWARPositions(t *testing.T) {
	// Exercise SWAR 8-byte fast path with #, ', and " at every alignment 0..17.
	for pos := 0; pos < 18; pos++ {
		prefix := strings.Repeat("a", pos)
		code, comment, has, err := SplitComment(prefix+"# note\r\n", 0)
		if err != nil || !has || code != prefix || comment != "note" {
			t.Fatalf("pos=%d (#): got (%q, %q, %v, %v)", pos, code, comment, has, err)
		}
		line := prefix + `"x # y"` + " # tail\n"
		code, comment, has, err = SplitComment(line, 0)
		if err != nil || !has || comment != "tail" || strings.TrimSpace(code) != prefix+`"x # y"` {
			t.Fatalf("pos=%d (quote): got (%q, %q, %v, %v)", pos, code, comment, has, err)
		}
	}
}

func TestParseEdgeLiteralReplacementCharAndNodeSlotsDebugQuote(t *testing.T) {
	// Literal U+FFFD is a valid UTF-8 character and valid 2-rune edge endpoint.
	edge, err := ParseEdge("\ufffda", 0)
	if err != nil || edge.From != "\ufffd" || edge.Shape != "" || edge.To != "a" {
		t.Fatalf("ParseEdge(\\ufffda) = (%+v, %v)", edge, err)
	}
	// Invalid node name with control chars uses Rust Debug escaping (\0, \u{7}).
	if _, serr := NodeSlots("[\x00]"); serr == nil || !strings.Contains(serr.Message, `"\0"`) {
		t.Fatalf("expected Rust \\0 debug format, got %+v", serr)
	}
	if _, serr := NodeSlots("[\x07]"); serr == nil || !strings.Contains(serr.Message, `"\u{7}"`) {
		t.Fatalf("expected Rust \\u{7} debug format, got %+v", serr)
	}
}

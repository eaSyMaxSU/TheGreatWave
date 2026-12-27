package gtl

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/eaSyMaxSU/TheGreatWave/internal/draw"
	"github.com/eaSyMaxSU/TheGreatWave/internal/errs"
	"github.com/eaSyMaxSU/TheGreatWave/scheme"
)

func findRustBinary(root string) string {
	if env := os.Getenv("TGW_RUST_REF"); env != "" {
		if _, err := os.Stat(env); err == nil {
			return env
		}
	}
	name := "tgw"
	if runtime.GOOS == "windows" {
		name = "tgw.exe"
	}
	cand := filepath.Join(root, "target", "release", name)
	if _, err := os.Stat(cand); err == nil {
		return cand
	}
	return ""
}

func repoRoot(t *testing.T) string {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	// internal/gtl -> repo root
	return filepath.Clean(filepath.Join(wd, "..", ".."))
}

func renderGTL(source string, indent uint8, s *scheme.Scheme) ([]byte, error) {
	net, err := Parse(source)
	if err != nil {
		return nil, err
	}
	scene := ComputeLayout(net)
	out, err := Write(net, scene, nil, indent, s)
	if err != nil {
		return nil, err
	}
	return out, nil
}

func TestExampleRoundTripsAndRanksLeftToRight(t *testing.T) {
	source := "@gtl\n@title Select and invert\n\nxor a b -> d\nnot d -> nd\nmux nd a b -> y\n"
	net, err := Parse(source)
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}
	if len(net.Gates) != 3 {
		t.Fatalf("expected 3 gates, got %d", len(net.Gates))
	}
	if net.Gates[0].Column != 1 || net.Gates[1].Column != 2 || net.Gates[2].Column != 3 {
		t.Fatalf("unexpected columns: %d, %d, %d", net.Gates[0].Column, net.Gates[1].Column, net.Gates[2].Column)
	}
	if net.Gates[2].Kind.InputCount() != 3 {
		t.Fatalf("expected mux input count 3, got %d", net.Gates[2].Kind.InputCount())
	}
	if net.Gates[1].Kind.InputCount() != 1 {
		t.Fatalf("expected not input count 1, got %d", net.Gates[1].Kind.InputCount())
	}
	if !net.Gates[1].Kind.Invert() {
		t.Fatalf("expected not to invert")
	}
	if net.Gates[0].Kind.Invert() {
		t.Fatalf("expected xor not to invert")
	}
	if got := Format(net); got != source {
		t.Fatalf("Format mismatch:\ngot:\n%s\nwant:\n%s", got, source)
	}
}

func TestQuotedIntegerStaysAName(t *testing.T) {
	net, err := Parse("@gtl\nand a \"1\" -> \"0\"\n")
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}
	op := net.Gates[0].Inputs[1]
	if op.IsConst || op.Name != "1" {
		t.Fatalf("expected Name(\"1\"), got %+v", op)
	}
	if net.Gates[0].Outputs[0] != "0" {
		t.Fatalf("expected output \"0\", got %q", net.Gates[0].Outputs[0])
	}
	tie, err := Parse("@gtl\nand a 1 -> y\n")
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}
	opTie := tie.Gates[0].Inputs[1]
	if !opTie.IsConst || opTie.Const != 1 {
		t.Fatalf("expected Const(1), got %+v", opTie)
	}
}

func hitsBody(path []draw.Point, gate *Symbol, own bool) bool {
	p := make([]draw.Point, len(path))
	copy(p, path)
	p[0].X += bubbleRadius + 1
	for i := 0; i+1 < len(p); i++ {
		a, b := p[i], p[i+1]
		x0, x1 := min(a.X, b.X)-1, max(a.X, b.X)+1
		y0, y1 := min(a.Y, b.Y)-1, max(a.Y, b.Y)+1
		left := gate.X
		if own {
			left += 14
		}
		if x1 > left && x0 < gate.X+gate.W && y1 > gate.Y && y0 < gate.Y+gate.H {
			return true
		}
	}
	return false
}

func TestChainsLineUpAndWiresStayOutOfOtherGates(t *testing.T) {
	net, err := Parse("@gtl\nand a b -> p\nnot p -> q\nxor p q -> r\n")
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}
	scene := ComputeLayout(net)
	if len(scene.Gates) != 3 {
		t.Fatalf("expected 3 gates, got %d", len(scene.Gates))
	}
	if !(scene.Gates[0].X < scene.Gates[1].X && scene.Gates[1].X < scene.Gates[2].X) {
		t.Fatalf("gates not ordered left to right: %+v", scene.Gates)
	}
	andGate := scene.Gates[0]
	notGate := scene.Gates[1]
	if andGate.Y+andGate.H/2 != notGate.Y+notGate.H/2 {
		t.Fatalf("NOT input not aligned with AND output: and=%+v not=%+v", andGate, notGate)
	}
	for _, path := range scene.Wires {
		for i := range scene.Gates {
			gate := &scene.Gates[i]
			own := false
			if len(path) > 0 {
				end := path[len(path)-1]
				own = end.X >= gate.X && end.X <= gate.X+gate.W && end.Y >= gate.Y && end.Y <= gate.Y+gate.H+selectDrop
			}
			if hitsBody(path, gate, own) {
				t.Fatalf("wire %+v crosses gate %+v", path, gate)
			}
		}
	}
	if len(scene.Dots) != 1 {
		t.Fatalf("expected 1 junction dot, got %d", len(scene.Dots))
	}
	var outPills, inPills int
	for _, pill := range scene.Pills {
		switch pill.Role {
		case RoleOutput:
			outPills++
		case RoleInput:
			inPills++
		}
	}
	if outPills != 1 || inPills != 2 {
		t.Fatalf("unexpected pill counts: out=%d in=%d", outPills, inPills)
	}
}

func TestMuxSelectEntersFromBelow(t *testing.T) {
	net, err := Parse("@gtl\nmux s a b -> y\n")
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}
	scene := ComputeLayout(net)
	gate := scene.Gates[0]
	var selectPill *Pill
	for i := range scene.Pills {
		if scene.Pills[i].Text == "s" {
			selectPill = &scene.Pills[i]
			break
		}
	}
	if selectPill == nil {
		t.Fatalf("select pill 's' not found")
	}
	if selectPill.Y <= gate.Y+gate.H {
		t.Fatalf("select pill %+v should be below gate %+v", selectPill, gate)
	}
	if len(gate.Data) != 2 || gate.Data[1]-gate.Data[0] < 16 {
		t.Fatalf("unexpected mux data marks: %+v", gate.Data)
	}
}

func TestMuxWiresReachOrderedPinsAroundInterveningGate(t *testing.T) {
	net, err := Parse(`@gtl
and a b -> raw
not raw -> inverted
nand c d -> select
mux select inverted raw -> y
`)
	if err != nil {
		t.Fatal(err)
	}
	scene := ComputeLayout(net)
	if len(scene.Gates) != 4 || len(scene.Gates[3].Data) != 2 {
		t.Fatalf("expected three drivers and a two-input mux, got %+v", scene.Gates)
	}
	raw, inverted, sel, mux := scene.Gates[0], scene.Gates[1], scene.Gates[2], scene.Gates[3]
	// The inverted outputs leave from the bubble centers. Raw must skip the NOT
	// and reach the lower (1) pin, not the upper (0) pin nearest its producer.
	selectPin := draw.Point{X: mux.X + mux.W/2, Y: mux.Y + mux.H - 8}
	want := map[draw.Point]draw.Point{
		selectPin:                      {X: sel.X + sel.W + bubbleRadius, Y: sel.Y + sel.H/2},
		{X: mux.X + 4, Y: mux.Data[0]}: {X: inverted.X + inverted.W + bubbleRadius, Y: inverted.Y + inverted.H/2},
		{X: mux.X + 4, Y: mux.Data[1]}: {X: raw.X + raw.W - 2, Y: raw.Y + raw.H/2},
	}
	for _, path := range scene.Wires {
		if len(path) < 2 {
			t.Fatalf("incomplete wire: %v", path)
		}
		end := path[len(path)-1]
		if end.X < mux.X || end.X > mux.X+mux.W {
			continue // Not a mux input.
		}
		if from, ok := want[end]; !ok || path[0] != from {
			t.Fatalf("unexpected mux wire %v; remaining pins: %v", path, want)
		}
		delete(want, end)
		if end == selectPin {
			// Only the last, upward stub may enter the slanted bottom edge.
			path = path[:len(path)-1]
			if below := path[len(path)-1]; below.X != end.X || below.Y <= mux.Y+mux.H {
				t.Fatalf("select pin %v not reached from below: %v", end, path)
			}
		}
		for i := range scene.Gates {
			gate := &scene.Gates[i]
			if hitsBody(path, gate, gate.Kind == KindMux && end != selectPin) {
				t.Fatalf("mux wire %v crosses gate %+v", path, gate)
			}
		}
	}
	if len(want) != 0 {
		t.Fatalf("unconnected mux pins: %v", want)
	}
}

func assertIntegerGeometry(t *testing.T, svg, name string) {
	t.Helper()
	for _, part := range strings.Split(svg, "<rect ")[1:] {
		tag, _, _ := strings.Cut(part, ">")
		for _, key := range []string{`x="`, `y="`, `width="`, `height="`} {
			_, rest, ok := strings.Cut(tag, key)
			if !ok {
				continue
			}
			num, _, _ := strings.Cut(rest, `"`)
			if _, err := strconv.ParseInt(num, 10, 64); err != nil {
				t.Fatalf("%s: non-integer rect %s%s: %v", name, key, num, err)
			}
		}
	}
}

func TestGTLEdgeCasesRenderAndRoundTrip(t *testing.T) {
	root := repoRoot(t)
	dir := filepath.Join(root, "tests", "fixtures", "gtl")
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("ReadDir: %v", err)
	}
	var paths []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".tgw") {
			paths = append(paths, filepath.Join(dir, e.Name()))
		}
	}
	sort.Strings(paths)
	if len(paths) < 17 {
		t.Fatalf("expected >= 17 gtl fixtures, got %d", len(paths))
	}

	readFile := func(p string) string {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatalf("ReadFile(%s): %v", p, err)
		}
		return string(b)
	}

	oneSVG, rerr := renderGTL(readFile(filepath.Join(dir, "one.tgw")), 0, &scheme.Light)
	if rerr != nil {
		t.Fatalf("one.tgw: %v", rerr)
	}
	exampleSVG, rerr := renderGTL(readFile(filepath.Join(root, "examples", "gtl.tgw")), 0, &scheme.Light)
	if rerr != nil {
		t.Fatalf("examples/gtl.tgw: %v", rerr)
	}

	for _, p := range paths {
		name := strings.TrimSuffix(filepath.Base(p), ".tgw")
		source := readFile(p)
		net, perr := Parse(source)
		if perr != nil {
			t.Fatalf("%s: Parse: %v", name, perr)
		}
		scene := ComputeLayout(net)
		svgBytes, werr := Write(net, scene, nil, 0, &scheme.Light)
		if werr != nil {
			t.Fatalf("%s: Write: %v", name, werr)
		}
		svg := string(svgBytes)
		if !strings.Contains(svg, `class="tgw gtl"`) {
			t.Fatalf("%s: missing class tgw gtl", name)
		}
		if !strings.Contains(svg, `translate(8,8)`) {
			t.Fatalf("%s: missing translate(8,8)", name)
		}
		if strings.Contains(svg, `<g><rect`) {
			t.Fatalf("%s: unexpected label pill <g><rect", name)
		}
		assertIntegerGeometry(t, svg, name)

		// Format round-trip & idempotence.
		converted := Format(net)
		convSVG, rerr := renderGTL(converted, 0, &scheme.Light)
		if rerr != nil {
			t.Fatalf("%s convert render: %v", name, rerr)
		}
		if string(convSVG) != svg {
			t.Fatalf("%s convert SVG mismatch", name)
		}
		net2, perr := Parse(converted)
		if perr != nil {
			t.Fatalf("%s re-parse: %v", name, perr)
		}
		if got := Format(net2); got != converted {
			t.Fatalf("%s Format not idempotent:\ngot:\n%s\nwant:\n%s", name, got, converted)
		}

		// CRLF equivalence.
		crlf := strings.ReplaceAll(source, "\n", "\r\n")
		crlfSVG, rerr := renderGTL(crlf, 0, &scheme.Light)
		if rerr != nil {
			t.Fatalf("%s crlf render: %v", name, rerr)
		}
		if string(crlfSVG) != svg {
			t.Fatalf("%s CRLF SVG mismatch", name)
		}

		// Dark scheme reuse without mutating layout.
		darkBytes, werr := Write(net, scene, []byte("stale data"), 0, &scheme.Dark)
		if werr != nil {
			t.Fatalf("%s dark write: %v", name, werr)
		}
		dark := string(darkBytes)
		if !strings.Contains(dark, scheme.Dark.Paper) {
			t.Fatalf("%s dark missing Paper color", name)
		}
		if strings.Count(dark, "<rect ") != strings.Count(svg, "<rect ") {
			t.Fatalf("%s dark geometry mismatch", name)
		}
	}

	commentsSVG, rerr := renderGTL(readFile(filepath.Join(dir, "comments.tgw")), 0, &scheme.Light)
	if rerr != nil || !bytes.Equal(commentsSVG, oneSVG) {
		t.Fatalf("comments.tgw != one.tgw (%v)", rerr)
	}
	wideSVG, rerr := renderGTL(readFile(filepath.Join(dir, "wide.tgw")), 0, &scheme.Light)
	if rerr != nil || !bytes.Equal(wideSVG, exampleSVG) {
		t.Fatalf("wide.tgw != examples/gtl.tgw (%v)", rerr)
	}
	if !strings.Contains(string(exampleSVG), ">XOR</text>") ||
		!strings.Contains(string(exampleSVG), ">NOT</text>") ||
		!strings.Contains(string(exampleSVG), ">MUX</text>") {
		t.Fatalf("example SVG missing gate labels")
	}

	nandSVG, rerr := renderGTL(readFile(filepath.Join(dir, "nand.tgw")), 0, &scheme.Light)
	if rerr != nil {
		t.Fatalf("nand.tgw: %v", rerr)
	}
	if strings.Count(string(nandSVG), "<circle ") != 1 {
		t.Fatalf("expected 1 circle in nand, got %d", strings.Count(string(nandSVG), "<circle "))
	}
	if strings.Count(string(oneSVG), "<circle ") != 0 {
		t.Fatalf("expected 0 circles in and, got %d", strings.Count(string(oneSVG), "<circle "))
	}
}

func TestReferenceOutputParity(t *testing.T) {
	root := repoRoot(t)

	// Always verify committed examples/gtl.svg byte-for-byte.
	exSrc, err := os.ReadFile(filepath.Join(root, "examples", "gtl.tgw"))
	if err != nil {
		t.Fatalf("read examples/gtl.tgw: %v", err)
	}
	exWant, err := os.ReadFile(filepath.Join(root, "examples", "gtl.svg"))
	if err != nil {
		t.Fatalf("read examples/gtl.svg: %v", err)
	}
	exWant = bytes.TrimSuffix(exWant, []byte("\n"))
	exGot, rerr := renderGTL(string(exSrc), 0, &scheme.Light)
	if rerr != nil {
		t.Fatalf("render examples/gtl.tgw: %v", rerr)
	}
	if !bytes.Equal(exGot, exWant) {
		t.Fatalf("examples/gtl.svg mismatch (got %d bytes, want %d bytes)", len(exGot), len(exWant))
	}

	rustBin := findRustBinary(root)
	if rustBin == "" {
		t.Skip("Rust reference binary not built (set TGW_RUST_REF or run cargo build --release)")
	}

	relInputs := []string{
		filepath.Join("examples", "gtl.tgw"),
		filepath.Join("tests", "fixtures", "gtl.tgw"),
	}
	gtlDir := filepath.Join(root, "tests", "fixtures", "gtl")
	entries, err := os.ReadDir(gtlDir)
	if err != nil {
		t.Fatalf("ReadDir: %v", err)
	}
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".tgw") {
			relInputs = append(relInputs, filepath.Join("tests", "fixtures", "gtl", e.Name()))
		}
	}
	sort.Strings(relInputs)

	tmpDir := t.TempDir()
	for _, rel := range relInputs {
		t.Run(filepath.ToSlash(rel), func(t *testing.T) {
			srcPath := filepath.Join(root, rel)
			srcBytes, err := os.ReadFile(srcPath)
			if err != nil {
				t.Fatalf("read %s: %v", rel, err)
			}
			net, perr := Parse(string(srcBytes))
			if perr != nil {
				t.Fatalf("%s: Parse: %v", rel, perr)
			}
			scene := ComputeLayout(net)

			runRust := func(args ...string) []byte {
				outPath := filepath.Join(tmpDir, "out.tmp")
				allArgs := append(append([]string{}, args...), srcPath, "-o", outPath)
				cmd := exec.Command(rustBin, allArgs...)
				if out, err := cmd.CombinedOutput(); err != nil {
					t.Fatalf("rust %v failed: %v\n%s", allArgs, err, out)
				}
				b, err := os.ReadFile(outPath)
				if err != nil {
					t.Fatalf("read rust output: %v", err)
				}
				return b
			}

			// 1. Compact SVG (CLI appends '\n').
			gotSVG, werr := Write(net, scene, nil, 0, &scheme.Light)
			if werr != nil {
				t.Fatalf("%s: Write(0): %v", rel, werr)
			}
			wantSVG := bytes.TrimSuffix(runRust(), []byte("\n"))
			if !bytes.Equal(gotSVG, wantSVG) {
				t.Fatalf("%s compact SVG mismatch (got %d, want %d)", rel, len(gotSVG), len(wantSVG))
			}

			// 2. Indented SVG (indent=2).
			gotIndent, werr := Write(net, scene, nil, 2, &scheme.Light)
			if werr != nil {
				t.Fatalf("%s: Write(2): %v", rel, werr)
			}
			wantIndent := runRust("--indent", "2")
			if !bytes.Equal(gotIndent, wantIndent) {
				t.Fatalf("%s indent2 SVG mismatch (got %d, want %d)", rel, len(gotIndent), len(wantIndent))
			}

			// 3. Canonical .tgw (--convert).
			gotConv := Format(net)
			wantConv := string(runRust("--convert"))
			if gotConv != wantConv {
				t.Fatalf("%s convert.tgw mismatch:\ngot:\n%q\nwant:\n%q", rel, gotConv, wantConv)
			}
		})
	}
}

func TestNilSafetyAndRetainedZeroAllocs(t *testing.T) {
	if Format(nil) != "" {
		t.Fatalf("Format(nil) != empty")
	}
	if s := ComputeLayout(nil); s == nil || s.Width <= 0 || s.Height <= 0 {
		t.Fatalf("ComputeLayout(nil) = %+v", s)
	}
	if out, err := Write(nil, nil, nil, 0, nil); err != nil || !bytes.HasPrefix(out, []byte("<svg ")) {
		t.Fatalf("Write(nil, nil) failed: err=%v", err)
	}

	net, err := Parse(stressGTL)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	scene := ComputeLayout(net)
	smallOut, werr := Write(net, scene, make([]byte, 0, 64), 0, &scheme.Light)
	if werr != nil {
		t.Fatalf("Write small buf: %v", werr)
	}
	wantOut, _ := Write(net, scene, nil, 0, &scheme.Light)
	if !bytes.Equal(smallOut, wantOut) {
		t.Fatalf("small-buffer output differs")
	}

	// Retained warm-buffer Write must do 0 allocations.
	buf := make([]byte, 0, cap(smallOut))
	allocs := testing.AllocsPerRun(20, func() {
		var e *errs.Error
		buf, e = Write(net, scene, buf[:0], 0, &scheme.Light)
		if e != nil {
			t.Fatal(e)
		}
	})
	if allocs != 0 {
		t.Fatalf("retained Write allocated %.1f times, want 0", allocs)
	}
}

func TestGTLBoundaryAndIndentedHeader(t *testing.T) {
	// Indented @gtl header is valid in Rust gtl.rs.
	if _, err := Parse("  @gtl\n  not a -> y\n"); err != nil {
		t.Fatalf("indented @gtl should succeed: %v", err)
	}
	// Exact max depth 64 succeeds.
	var deep strings.Builder
	deep.WriteString("@gtl\nand a b -> s0\n")
	for i := 1; i < 64; i++ {
		fmt.Fprintf(&deep, "not s%d -> s%d\n", i-1, i)
	}
	net, err := Parse(deep.String())
	if err != nil {
		t.Fatalf("depth 64 should succeed: %v", err)
	}
	if net.Gates[len(net.Gates)-1].Column != 64 {
		t.Fatalf("last column = %d, want 64", net.Gates[len(net.Gates)-1].Column)
	}
	// Exact max 256 gates succeeds.
	var many strings.Builder
	many.WriteString("@gtl\n")
	for i := 0; i < 256; i++ {
		fmt.Fprintf(&many, "and a b -> s%d\n", i)
	}
	if _, err := Parse(many.String()); err != nil {
		t.Fatalf("256 gates should succeed: %v", err)
	}
}

func TestGTLEdgeCasesAreErrors(t *testing.T) {
	cases := []struct {
		source string
		needle string
	}{
		{"", "@gtl takes no arguments"},
		{"# just comment\n", "a gate netlist starts with @gtl"},
		{"and a b -> y\n", "a gate netlist starts with @gtl"},
		{"@gtl extra\n", "@gtl takes no arguments"},
		{"@gtl\n@gtl\n", "duplicate @gtl"},
		{"@gtl\n@title a\n@title b\n", "duplicate @title"},
		{"@gtl\n@footer a\n@footer b\n", "duplicate @footer"},
		{"@gtl\n@end\n", "@end is not used"},
		{"@gtl\n@asm\n", "@asm is not used"},
		{"@gtl\n@hls\n", "@hls is not used"},
		{"@gtl\n@wvf\n", "@wvf is not used"},
		{"@gtl\n@nope\n", "unknown directive"},
		{"@gtl\nand a b -> y\n@title later\n", "directives belong before"},
		{"@gtl\nbuf a -> y\n", "unknown gate"},
		{"@gtl\nbuf a -> y\n", "and, or, not, nand, nor, xor, xnor, mux"},
		{"@gtl\nand a -> y\n", "takes 2 inputs"},
		{"@gtl\nnot a b -> y\n", "takes 1 input"},
		{"@gtl\nmux s a -> y\n", "takes 3 inputs"},
		{"@gtl\nnot a -> y z\n", "takes 1 output"},
		{"@gtl\nnot a\n", "needs a kind, inputs, ->, and an output"},
		{"@gtl\nnot a -> \"\"\n", "result needs a name"},
		{"@gtl\nnot a -> ->\n", "result needs a name"},
		{"@gtl\nand a b -> y\nor c d -> y\n", "duplicate result"},
		{"@gtl\nand d a -> y\nnot b -> d\n", "not defined yet"},
		{"@gtl\nand a y -> y\n", "own output"},
		{"@gtl\nand b x -> a\nand a y -> b\n", "not defined yet"},
		{"@gtl\nand a b c d e f g h i -> y\n", "exceeds 8 inputs"},
		{"@gtl\nnot a -> b c d e f g h i j\n", "exceeds 8 outputs"},
	}
	for _, tc := range cases {
		_, err := Parse(tc.source)
		if err == nil {
			t.Fatalf("expected error for %q, got nil", tc.source)
		}
		if !strings.Contains(err.Message, tc.needle) {
			t.Fatalf("%q -> %q does not contain %q", tc.source, err.Message, tc.needle)
		}
		if err.Offset > len(tc.source) {
			t.Fatalf("%q -> offset %d > len %d", tc.source, err.Offset, len(tc.source))
		}
	}

	var deep strings.Builder
	deep.WriteString("@gtl\nand a b -> s0\n")
	for i := 1; i <= 64; i++ {
		fmt.Fprintf(&deep, "not s%d -> s%d\n", i-1, i)
	}
	_, err := Parse(deep.String())
	if err == nil || !strings.Contains(err.Message, "64") {
		t.Fatalf("expected depth > 64 error, got %v", err)
	}

	var many strings.Builder
	many.WriteString("@gtl\n")
	for i := 0; i <= 256; i++ {
		fmt.Fprintf(&many, "and a b -> s%d\n", i)
	}
	_, err = Parse(many.String())
	if err == nil || !strings.Contains(err.Message, "256") {
		t.Fatalf("expected > 256 gates error, got %v", err)
	}
}

func TestBOMAndUnicodeWidthsAndFormatIdempotence(t *testing.T) {
	// UTF-8 BOM stripped cleanly and error offsets include BOM bytes.
	bomOK := "\ufeff@gtl\nand 甲 乙 -> 和\n"
	noBOM := "@gtl\nand 甲 乙 -> 和\n"
	svgBOM, err := renderGTL(bomOK, 0, &scheme.Light)
	if err != nil {
		t.Fatalf("bomOK failed: %v", err)
	}
	svgPlain, err := renderGTL(noBOM, 0, &scheme.Light)
	if err != nil {
		t.Fatalf("noBOM failed: %v", err)
	}
	if !bytes.Equal(svgBOM, svgPlain) {
		t.Fatalf("BOM SVG differs from non-BOM SVG")
	}

	_, perr := Parse("\ufeff@gtl extra\n")
	if perr == nil || perr.Offset != 3 {
		t.Fatalf("expected error offset 3 after BOM, got %v", perr)
	}

	// Format preserves special names, constants, comments, trailing empty comments, and unicode.
	special := "# top\n@gtl # header\n@title \"  spaced # title  \"\n@footer \"line1\\nline2\"\n\nand \"01\" -1 -> \"a+b\"\nnot \"a+b\" -> \"->\"\n# end\n"
	net, perr := Parse(special)
	if perr != nil {
		t.Fatalf("Parse special failed: %v", perr)
	}
	formatted := Format(net)
	net2, perr := Parse(formatted)
	if perr != nil {
		t.Fatalf("Parse formatted failed: %v\n%s", perr, formatted)
	}
	if formatted2 := Format(net2); formatted2 != formatted {
		t.Fatalf("Format not idempotent:\n%s\nvs\n%s", formatted, formatted2)
	}
}

func TestDeterminismAndBufferReuse(t *testing.T) {
	// Complex multi-column fanout and column-skipping detours should be 100% deterministic.
	src := `@gtl
@title Routing Stress
@footer Bottom note

and a b -> n1
or c d -> n2
xor a c -> n3
nand n1 n2 -> n4
nor n2 n3 -> n5
xnor n1 n3 -> n6
mux n4 n1 n6 -> out1
and n5 out1 -> out2
or n1 n4 -> out3
`
	first, err := renderGTL(src, 0, &scheme.Light)
	if err != nil {
		t.Fatalf("first render: %v", err)
	}
	net, perr := Parse(src)
	if perr != nil {
		t.Fatalf("Parse: %v", perr)
	}
	scene := ComputeLayout(net)
	buf := []byte("garbage prefix that must be cleared")
	for i := 0; i < 20; i++ {
		var werr *errs.Error
		buf, werr = Write(net, scene, buf, 0, &scheme.Light)
		if werr != nil {
			t.Fatalf("Write %d: %v", i, werr)
		}
		if !bytes.Equal(buf, first) {
			t.Fatalf("non-deterministic or dirty-buffer output on iteration %d", i)
		}
		buf = append(buf, []byte("trailing junk")...)
	}
	// nil scheme defaults to Light
	nilSchemeOut, werr := Write(net, scene, nil, 0, nil)
	if werr != nil || !bytes.Equal(nilSchemeOut, first) {
		t.Fatalf("nil scheme mismatch: err=%v", werr)
	}
}

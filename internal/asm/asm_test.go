package asm

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/eaSyMaxSU/TheGreatWave/internal/draw"
	"github.com/eaSyMaxSU/TheGreatWave/internal/errs"
	"github.com/eaSyMaxSU/TheGreatWave/scheme"
)

const handshakeSource = `@asm
@title Bus handshake

idle:
  req=0
  ack=0
  ? start
    0 idle
    1 (req=1) wait

wait:
  ack=1
  ? done
    0 ? hold
      0 wait
      1 idle
    1 idle
`

func repoRoot(t *testing.T) string {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	return filepath.Clean(filepath.Join(wd, "..", ".."))
}

func renderASM(source string, indent uint8, s *scheme.Scheme) (string, *errs.Error) {
	chart, err := Parse(source)
	if err != nil {
		return "", err
	}
	scene := ComputeLayout(chart)
	out, err := Write(chart, scene, nil, indent, s)
	if err != nil {
		return "", err
	}
	return string(out), nil
}

func renderASMMust(t *testing.T, source string, indent uint8, s *scheme.Scheme) string {
	t.Helper()
	svg, err := renderASM(source, indent, s)
	if err != nil {
		t.Fatalf("render failed: %v\nsource:\n%s", err, source)
	}
	return svg
}

// --- Tests ported from src/asm.rs ---

func TestCanonicalFormIsStable(t *testing.T) {
	chart, err := Parse(handshakeSource)
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}
	txt := Format(chart)
	if txt != handshakeSource {
		t.Fatalf("Format mismatch:\ngot:\n%s\nwant:\n%s", txt, handshakeSource)
	}
	re, err := Parse(txt)
	if err != nil {
		t.Fatalf("re-Parse failed: %v", err)
	}
	if Format(re) != txt {
		t.Fatalf("Format not idempotent:\ngot:\n%s\nwant:\n%s", Format(re), txt)
	}
}

func TestWiderIndentAndSwappedExitsCanonicalize(t *testing.T) {
	source := `@asm
@title Bus handshake

idle:
    req=0
    ack=0
    ? start
        1 (req=1) wait
        0 idle

wait:
    ack=1
    ? done
        1 idle
        0 ? hold
            1 idle
            0 wait
`
	chart, err := Parse(source)
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}
	if got := Format(chart); got != handshakeSource {
		t.Fatalf("Format mismatch:\ngot:\n%s\nwant:\n%s", got, handshakeSource)
	}
}

func TestCommentsStayWithTheirLines(t *testing.T) {
	source := `# chart
@asm # kind
# heading
@title Bus handshake

# first
idle: # state
  # moore
  req=0
  ? start # test
    0 idle # loop
    1 (req=1) idle
# tail
`
	chart, err := Parse(source)
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}
	txt := Format(chart)
	for _, want := range []string{
		"# chart\n@asm # kind\n",
		"# heading\n@title Bus handshake\n",
		"# first\nidle: # state\n",
		"# moore\n  req=0\n",
		"? start # test\n",
		"0 idle # loop\n",
		"# tail\n",
	} {
		if !strings.Contains(txt, want) {
			t.Fatalf("missing %q in:\n%s", want, txt)
		}
	}
	re, err := Parse(txt)
	if err != nil {
		t.Fatalf("re-Parse failed: %v", err)
	}
	if Format(re) != txt {
		t.Fatalf("Format not idempotent:\ngot:\n%s\nwant:\n%s", Format(re), txt)
	}
}

func TestDuplicateUnknownAndMissingExitsAreErrors(t *testing.T) {
	if _, err := Parse("@asm\ns:\n  > s\ns:\n  > s\n"); err == nil || !strings.Contains(err.Message, "duplicate state") {
		t.Fatalf("expected duplicate state error, got %v", err)
	}
	if _, err := Parse("@asm\ns:\n  > missing\n"); err == nil || !strings.Contains(err.Message, "missing") || !strings.Contains(err.Message, "states are s") {
		t.Fatalf("expected unknown state error, got %v", err)
	}
	if _, err := Parse("@asm\ns:\n  ? a\n    0 s\n"); err == nil || !strings.Contains(err.Message, "exits 0 and 1") {
		t.Fatalf("expected missing exit error, got %v", err)
	}
	if _, err := Parse("@asm\ns:\n  ? a\n    0 s\n    1 s\n    0 s\n"); err == nil || !strings.Contains(err.Message, "extra exit") {
		t.Fatalf("expected extra exit error, got %v", err)
	}
}

func TestCapsAreErrors(t *testing.T) {
	var deep strings.Builder
	deep.WriteString("@asm\ns:\n  ? a\n")
	pad := "    "
	for level := 0; level < 33; level++ {
		if level > 0 {
			deep.WriteString(pad)
			deep.WriteString("0 ? a\n")
			pad += "  "
		}
	}
	deep.WriteString(pad + "0 s\n")
	deep.WriteString(pad + "1 s\n")
	if _, err := Parse(deep.String()); err == nil || !strings.Contains(err.Message, "32") {
		t.Fatalf("expected depth cap error, got %v", err)
	}

	var many strings.Builder
	many.WriteString("@asm\n")
	for i := 0; i <= 256; i++ {
		fmt.Fprintf(&many, "s%d:\n  > s0\n", i)
	}
	if _, err := Parse(many.String()); err == nil || !strings.Contains(err.Message, "256") {
		t.Fatalf("expected state cap error, got %v", err)
	}

	var lines strings.Builder
	lines.WriteString("@asm\ns:\n")
	for i := 0; i < 32; i++ {
		fmt.Fprintf(&lines, "  out%d\n", i)
	}
	lines.WriteString("  > s\n")
	if _, err := Parse(lines.String()); err == nil || !strings.Contains(err.Message, "32 lines") {
		t.Fatalf("expected line cap error, got %v", err)
	}
}

// --- Tests ported from src/asm_layout.rs ---

func TestSpineLinkIsAStraightArrowIntoTheNextState(t *testing.T) {
	chart, err := Parse("@asm\na:\n  > b\nb:\n")
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}
	scene := ComputeLayout(chart)
	var states []Node
	for _, node := range scene.Nodes {
		if node.Kind == KindState {
			states = append(states, node)
		}
	}
	if len(states) != 2 {
		t.Fatalf("len(states) = %d, want 2", len(states))
	}
	from, to := states[0], states[1]
	if from.X+from.W/2 != to.X+to.W/2 {
		t.Fatalf("state centers differ: %d vs %d", from.X+from.W/2, to.X+to.W/2)
	}
	spine := from.X + from.W/2
	found := false
	for _, seg := range scene.Segs {
		if seg.Arrow && seg.X0 == spine && seg.X1 == spine && seg.Y1 == to.Y && seg.Y0 == from.Y+from.H {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected straight spine arrow from (%d,%d) to (%d,%d)", spine, from.Y+from.H, spine, to.Y)
	}
}

func TestHandshakeKeepsConditionalOutputAndALeftReturn(t *testing.T) {
	source := "@asm\n@title Bus handshake\n\nidle:\n  req=0\n  ack=0\n  ? start\n    0 idle\n    1 (req=1) wait\n\nwait:\n  ack=1\n  ? done\n    0 ? hold\n        0 wait\n        1 idle\n    1 idle\n"
	chart, err := Parse(source)
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}
	scene := ComputeLayout(chart)
	hasDiamond := false
	hasCond := false
	var idle *Node
	for i := range scene.Nodes {
		n := &scene.Nodes[i]
		if n.Kind == KindDiamond {
			hasDiamond = true
		}
		if n.Kind == KindCond && slices.ContainsFunc(n.Lines, func(l string) bool { return strings.Contains(l, "req=1") }) {
			hasCond = true
		}
		if n.Kind == KindState && len(n.Lines) > 0 && n.Lines[0] == "idle" {
			idle = n
		}
	}
	if !hasDiamond || !hasCond || idle == nil {
		t.Fatalf("missing diamond (%v), cond (%v), or idle (%v)", hasDiamond, hasCond, idle != nil)
	}
	center := idle.X + idle.W/2
	leftReturn := false
	for _, seg := range scene.Segs {
		if seg.X0 < center-8 || seg.X1 < center-8 {
			leftReturn = true
			break
		}
	}
	if !leftReturn {
		t.Fatalf("expected back-edge to use left channel (< %d)", center-8)
	}
	for _, node := range scene.Nodes {
		if node.W < 4 || node.H < 4 {
			t.Fatalf("node too small: %+v", node)
		}
	}
}

func TestDecisionWiresReachTheirStatesWithoutCrossingNodes(t *testing.T) {
	chart, err := Parse(`@asm
wait:
  ? ready
    1 (take=1) send
    0 wait
delay:
  > wait
send:
  > delay
`)
	if err != nil {
		t.Fatal(err)
	}
	scene := ComputeLayout(chart)
	top, bottom := map[string]draw.Point{}, map[string]draw.Point{}
	var right, left draw.Point
	for _, node := range scene.Nodes {
		name := node.Lines[0]
		top[name] = draw.Point{X: node.X + node.W/2, Y: node.Y}
		bottom[name] = draw.Point{X: node.X + node.W/2, Y: node.Y + node.H}
		switch node.Kind {
		case KindDiamond:
			right = draw.Point{X: node.X + node.W, Y: node.Y + node.H/2}
		case KindCond:
			left = draw.Point{X: node.X, Y: node.Y + node.H/2}
		}
	}
	// Zero loops back. One goes through the conditional output and skips delay.
	type target struct {
		at    draw.Point
		arrow bool
	}
	want := map[draw.Point]target{
		bottom["wait"]:   {top["ready"], false},
		bottom["ready"]:  {top["wait"], true},
		right:            {left, false},
		bottom["take=1"]: {top["send"], true},
		bottom["delay"]:  {top["wait"], true},
		bottom["send"]:   {top["delay"], true},
	}
	if len(scene.Paths) != len(want)+1 {
		t.Fatalf("expected an entry arrow and %d routes, got %d paths", len(want), len(scene.Paths))
	}
	for _, path := range scene.Paths {
		pts := path.Points
		if len(pts) < 2 {
			t.Fatalf("incomplete path: %+v", path)
		}
		for i, a := range pts[:len(pts)-1] {
			b := pts[i+1]
			if a.X != b.X && a.Y != b.Y {
				t.Fatalf("diagonal segment %v -> %v", a, b)
			}
			for _, n := range scene.Nodes {
				if max(a.X, b.X) > n.X && min(a.X, b.X) < n.X+n.W &&
					max(a.Y, b.Y) > n.Y && min(a.Y, b.Y) < n.Y+n.H {
					t.Fatalf("segment %v -> %v crosses %q", a, b, n.Lines[0])
				}
			}
		}
		from, to := pts[0], pts[len(pts)-1]
		if from.Y < top["wait"].Y && to == top["wait"] && path.Arrow {
			continue // Initial entry arrow.
		}
		if dst, ok := want[from]; !ok || to != dst.at || path.Arrow != dst.arrow {
			t.Fatalf("unexpected path %+v; remaining targets: %v", path, want)
		}
		delete(want, from)
	}
	if len(want) != 0 {
		t.Fatalf("missing routes: %v", want)
	}
}

// --- Tests ported from src/asm_emit.rs ---

func TestGeometryStaysOnIntegersAndJoinsTheNextState(t *testing.T) {
	source := `@asm
@title Bus handshake

idle:
  req=0
  ack=0
  ? start
    0 idle
    1 (req=1) wait

wait:
  > idle
`
	svg := renderASMMust(t, source, 0, &scheme.Light)
	for _, needle := range []string{`class="tgw asm"`, `>req=1<`, `>idle<`, `<polygon `} {
		if !strings.Contains(svg, needle) {
			t.Fatalf("missing %q in svg", needle)
		}
	}
	if strings.Contains(svg, `<g><rect`) {
		t.Fatalf("unexpected label pill in svg")
	}
	assertIntegerGeometry(t, "geometry", svg)
}

func TestSegmentsJoinIntoWiresThatEndAtArrows(t *testing.T) {
	segs := []Seg{
		{X0: 0, Y0: 0, X1: 0, Y1: 10, Arrow: false},
		{X0: 0, Y0: 10, X1: 20, Y1: 10, Arrow: true},
		{X0: 20, Y0: 10, X1: 20, Y1: 30, Arrow: true},
	}
	paths := BuildPolylines(segs)
	if len(paths) != 2 {
		t.Fatalf("len(paths) = %d, want 2", len(paths))
	}
	wantPts := []draw.Point{{X: 0, Y: 0}, {X: 0, Y: 10}, {X: 20, Y: 10}}
	if !paths[0].Arrow || !slices.Equal(paths[0].Points, wantPts) {
		t.Fatalf("paths[0] = %+v, want %+v", paths[0], wantPts)
	}
	trimmed := trimmedInto(paths[0].Points, nil)
	wantTrim := []draw.Point{{X: 0, Y: 0}, {X: 0, Y: 10}, {X: 14, Y: 10}}
	if !slices.Equal(trimmed, wantTrim) {
		t.Fatalf("trimmed = %v, want %v", trimmed, wantTrim)
	}
}

// --- Tests ported from tests/render.rs ---

func TestASMChartRoundTripsAndStaysOnThePixelGrid(t *testing.T) {
	root := repoRoot(t)
	raw, err := os.ReadFile(filepath.Join(root, "tests", "fixtures", "asm.tgw"))
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	source := string(raw)
	chart, perr := Parse(source)
	if perr != nil {
		t.Fatalf("Parse failed: %v", perr)
	}
	svg := renderASMMust(t, source, 0, &scheme.Light)
	for _, needle := range []string{`class="tgw asm"`, `>idle</text>`, `>req=1</text>`, `<polygon`} {
		if !strings.Contains(svg, needle) {
			t.Fatalf("missing %q", needle)
		}
	}
	if strings.Contains(svg, `<g><rect`) {
		t.Fatalf("unexpected label pill")
	}
	converted := Format(chart)
	if got := renderASMMust(t, converted, 0, &scheme.Light); got != svg {
		t.Fatalf("round-trip SVG differs")
	}
	re, perr := Parse(converted)
	if perr != nil {
		t.Fatalf("re-parse failed: %v", perr)
	}
	if Format(re) != converted {
		t.Fatalf("Format not idempotent")
	}
	assertIntegerGeometry(t, "asm", svg)

	dark := renderASMMust(t, source, 0, &scheme.Dark)
	if !strings.Contains(dark, scheme.Dark.Wire) || !strings.Contains(dark, scheme.Dark.Paper) || !strings.Contains(dark, `class="tgw asm"`) {
		t.Fatalf("dark scheme mismatch")
	}
}

func TestASMEdgeCasesRenderAndRoundTrip(t *testing.T) {
	dir := filepath.Join(repoRoot(t), "tests", "fixtures", "asm")
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("readdir: %v", err)
	}
	var paths []string
	for _, entry := range entries {
		if !entry.IsDir() && strings.HasSuffix(entry.Name(), ".tgw") {
			paths = append(paths, filepath.Join(dir, entry.Name()))
		}
	}
	slices.Sort(paths)
	if len(paths) < 18 {
		t.Fatalf("expected >= 18 fixtures, got %d", len(paths))
	}

	spineRaw, err := os.ReadFile(filepath.Join(dir, "spine.tgw"))
	if err != nil {
		t.Fatalf("read spine.tgw: %v", err)
	}
	spineSVG := renderASMMust(t, string(spineRaw), 0, &scheme.Light)

	for _, p := range paths {
		name := strings.TrimSuffix(filepath.Base(p), ".tgw")
		raw, err := os.ReadFile(p)
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		source := string(raw)
		if strings.Contains(source, "\r") {
			t.Fatalf("%s contains CR", name)
		}
		chart, perr := Parse(source)
		if perr != nil {
			t.Fatalf("%s parse: %v", name, perr)
		}
		svg := renderASMMust(t, source, 0, &scheme.Light)
		if !strings.Contains(svg, `class="tgw asm"`) {
			t.Fatalf("%s missing class", name)
		}
		if strings.Contains(svg, `<g><rect`) {
			t.Fatalf("%s unexpected label pill", name)
		}
		assertIntegerGeometry(t, name, svg)
		assertWellFormedSVG(t, name, svg)

		converted := Format(chart)
		if got := renderASMMust(t, converted, 0, &scheme.Light); got != svg {
			t.Fatalf("%s convert SVG mismatch", name)
		}
		re, perr := Parse(converted)
		if perr != nil {
			t.Fatalf("%s re-parse: %v", name, perr)
		}
		if Format(re) != converted {
			t.Fatalf("%s Format not stable", name)
		}

		crlf := strings.ReplaceAll(source, "\n", "\r\n")
		if got := renderASMMust(t, crlf, 0, &scheme.Light); got != svg {
			t.Fatalf("%s crlf SVG mismatch", name)
		}

		dark := renderASMMust(t, source, 0, &scheme.Dark)
		if strings.Contains(svg, `"#000"`) && !strings.Contains(dark, scheme.Dark.Ink) {
			t.Fatalf("%s dark ink missing", name)
		}
		if !strings.Contains(dark, scheme.Dark.Paper) {
			t.Fatalf("%s dark paper missing", name)
		}
		if strings.Count(dark, `<rect `) != strings.Count(svg, `<rect `) {
			t.Fatalf("%s dark rect count mismatch", name)
		}
	}

	commentsRaw, err := os.ReadFile(filepath.Join(dir, "comments.tgw"))
	if err != nil {
		t.Fatalf("read comments.tgw: %v", err)
	}
	if got := renderASMMust(t, string(commentsRaw), 0, &scheme.Light); got != spineSVG {
		t.Fatalf("comments.tgw should render identically to spine.tgw")
	}

	wideRaw, err := os.ReadFile(filepath.Join(dir, "wide.tgw"))
	if err != nil {
		t.Fatalf("read wide.tgw: %v", err)
	}
	canonical := "@asm\n\na:\n  ? q\n    0 a\n    1 b\n\nb:\n"
	if renderASMMust(t, string(wideRaw), 0, &scheme.Light) != renderASMMust(t, canonical, 0, &scheme.Light) {
		t.Fatalf("wide.tgw should match canonical rendering")
	}
}

func TestASMEdgeCasesAreErrors(t *testing.T) {
	cases := []struct {
		source string
		needle string
	}{
		{"", "@asm takes no arguments"},
		{"# only comment\n", "starts with @asm"},
		{"@wvf\n", "starts with @asm"},
		{"  @asm\n", "starts with @asm"},
		{"@asm extra\n", "@asm takes no arguments"},
		{"@asm\n@asm\n", "already started"},
		{"@asm\n@title a\n@title b\n", "duplicate @title"},
		{"@asm\n@footer a\n@footer b\n", "duplicate @footer"},
		{"@asm\n  s:\n", "beginning of the line"},
		{"@asm\n@end\n", "@end is not used"},
		{"@asm\n@nope\n", "unknown directive"},
		{"@asm\na:\n@title later\n", "directives belong before"},
		{"@asm\na:\n@footer later\n", "directives belong before"},
		{"@asm\na:\n  @title inside\n", "directives belong before"},
		{"@asm\na\n", "followed by ':'"},
		{"@asm\n:\n", "state needs a name"},
		{"@asm\n\"\":\n", "state needs a name"},
		{"@asm\na:b:\n", "must be quoted"},
		{"@asm\ngo on:\n", "must be quoted"},
		{"@asm\na:\n  out\n  > a\n  more\n", "Moore outputs come before"},
		{"@asm\na:\n  > b\n  > a\n", "one exit"},
		{"@asm\na:\n  > a\n  ? q\n    0 a\n    1 a\n", "one exit"},
		{"@asm\na:\n  > a\n    nested\n", "cannot contain nested lines"},
		{"@asm\na:\n  >\n", "link needs a state name"},
		{"@asm\na:\n  > a extra\n", "unexpected text after the state name"},
		{"@asm\na:\n  ?\n", "decision needs a condition"},
		{"@asm\na:\n  ? q\n", "exits 0 and 1"},
		{"@asm\na:\n  ? q\n    0 a\n", "exits 0 and 1"},
		{"@asm\na:\n  ? q\n    0 a\n    0 a\n", "exits 0 and 1"},
		{"@asm\na:\n  ? q\n    0 a\n    1 a\n    0 a\n", "extra exit"},
		{"@asm\na:\n  ? q\n    0 a\n      1 a\n", "cannot contain nested lines"},
		{"@asm\na:\n  ? q\n    2 a\n    1 a\n", "start with 0 or 1"},
		{"@asm\na:\n  ? q\n    0a\n    1 a\n", "put a space after the exit digit"},
		{"@asm\na:\n  ? q\n    0 (req=1)\n    1 a\n", "needs a state or a nested ?"},
		{"@asm\na:\n  ? q\n    0 (req=1 a\n    1 a\n", "unclosed conditional output"},
		{"@asm\na:\n  ? q\n    0 ?\n    1 a\n", "decision needs a condition"},
		{"@asm\na:\n  ? q\n    0 ? r\n    1 a\n", "exits 0 and 1"},
		{"@asm\na:\n  ? q\n    0 a\n   1 a\n", "exits 0 and 1"},
		{"@asm\na:\n  ? q\n    0 a\n     1 a\n", "cannot contain nested lines"},
		{"@asm\na:\n  ? q\n    0 ? r\n      0 a\n     1 a\n    1 a\n", "share an indent"},
		{"@asm\n  ? q\n", "beginning of the line"},
		{"@asm\na:\n  > missing\nb:\n", "states are a, b"},
		{"@asm\na:\n  > a\na:\n", "duplicate state"},
		{"\ufeff@asm\ns:\n  > missing\n", "missing"},
	}
	for _, tc := range cases {
		_, err := Parse(tc.source)
		if err == nil {
			t.Fatalf("expected error containing %q for %q, got nil", tc.needle, tc.source)
		}
		if !strings.Contains(err.Message, tc.needle) {
			t.Fatalf("%q -> %q, want substring %q", tc.source, err.Message, tc.needle)
		}
		if err.Offset > len(tc.source) {
			t.Fatalf("%q -> offset %d > len %d", tc.source, err.Offset, len(tc.source))
		}
	}

	// Verify BOM offset shifting.
	_, err := Parse("\ufeff@asm extra\n")
	if err == nil || err.Offset != 3 {
		t.Fatalf("expected BOM-shifted offset 3, got %v", err)
	}
}

func TestRetainedSceneAndBufferReuse(t *testing.T) {
	chart, err := Parse(handshakeSource)
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}
	scene := ComputeLayout(chart)

	// Render dark first to verify Scene is immutable and theme-independent.
	dark, err := Write(chart, scene, nil, 0, &scheme.Dark)
	if err != nil {
		t.Fatalf("Write dark failed: %v", err)
	}
	if !strings.Contains(string(dark), `fill="#10151f"`) {
		t.Fatalf("dark background missing")
	}

	// Reuse a dirty buffer.
	buf := []byte("stale junk that must be discarded")
	light, err := Write(chart, scene, buf, 0, &scheme.Light)
	if err != nil {
		t.Fatalf("Write light failed: %v", err)
	}
	if bytes.Equal(light, dark) {
		t.Fatalf("light and dark outputs should differ")
	}
	if !bytes.HasPrefix(light, []byte("<svg ")) {
		t.Fatalf("stale prefix not cleared: %q", light[:min(40, len(light))])
	}
}

func TestFormatEdgeCasesAndIdempotence(t *testing.T) {
	sources := []string{
		"@asm\n",
		"@asm #\n@title\n@footer\n",
		"@asm\n@title \"a # b\"\n@footer \"x\\ny\"\n\n\"s:1\":\n  \"? x\"\n  \"> y\"\n  \"@z\"\n  \"#c\"\n  \"a\\\\b\"\n  \"lead \"\n  \"\\u0001\"\n  ? \"c#1\"\n    0 (\"a(b)\") ? \"d#2\"\n      0 \"s:1\"\n      1 \"s:1\"\n    1 (\"x'y\") \"s:1\"\n",
		"@asm\n\n# c\ns:\n  # o\n  a\n  # l\n  > s\n# end\n",
		"\ufeff@asm\ns:\n  > s\n",
	}
	for i, src := range sources {
		chart, err := Parse(src)
		if err != nil {
			t.Fatalf("case %d parse: %v", i, err)
		}
		first := Format(chart)
		re, err := Parse(first)
		if err != nil {
			t.Fatalf("case %d re-parse: %v\nformatted:\n%s", i, err, first)
		}
		second := Format(re)
		if first != second {
			t.Fatalf("case %d not idempotent:\nfirst:\n%s\nsecond:\n%s", i, first, second)
		}
		svg1 := renderASMMust(t, src, 0, &scheme.Light)
		svg2 := renderASMMust(t, first, 0, &scheme.Light)
		if svg1 != svg2 {
			t.Fatalf("case %d SVG differs after Format", i)
		}
	}

	// Empty chart with title and footer exercises emptyScene.
	svgEmpty := renderASMMust(t, "@asm\n@title Empty\n@footer Note\n", 0, &scheme.Light)
	assertWellFormedSVG(t, "empty-titled", svgEmpty)
	if !strings.Contains(svgEmpty, ">Empty</text>") || !strings.Contains(svgEmpty, ">Note</text>") {
		t.Fatalf("empty chart missing title/footer: %s", svgEmpty)
	}
	if Format(nil) != "" {
		t.Fatalf("Format(nil) should be empty")
	}
}

func TestUnicodeWidthsAndLayout(t *testing.T) {
	source := "@asm\n@title 状态机 🌊\n@footer 中文注释\n\n空闲:\n  输出=\"就绪\"\n  ? 条件\n    0 空闲\n    1 (标志=1) 等待\n\n等待:\n  > 空闲\n"
	chart, err := Parse(source)
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}
	scene := ComputeLayout(chart)
	if scene.Width < 100 || scene.Height < 100 {
		t.Fatalf("unexpectedly small scene: %dx%d", scene.Width, scene.Height)
	}
	svg, err := Write(chart, scene, nil, 0, &scheme.Light)
	if err != nil {
		t.Fatalf("Write failed: %v", err)
	}
	s := string(svg)
	for _, want := range []string{"状态机 🌊", "中文注释", "空闲", "等待", "标志=1"} {
		if !strings.Contains(s, want) {
			t.Fatalf("missing %q in SVG", want)
		}
	}
	assertIntegerGeometry(t, "unicode-extra", s)
	assertWellFormedSVG(t, "unicode-extra", s)
}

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

func TestCheckedInGoldenParity(t *testing.T) {
	root := repoRoot(t)
	goldens := []struct {
		name string
		tgw  string
		svg  string
	}{
		{"fixtures/asm", filepath.Join(root, "tests", "fixtures", "asm.tgw"), filepath.Join(root, "tests", "fixtures", "asm.svg")},
		{"examples/asm", filepath.Join(root, "examples", "asm.tgw"), filepath.Join(root, "examples", "asm.svg")},
	}
	for _, g := range goldens {
		t.Run(g.name, func(t *testing.T) {
			src, err := os.ReadFile(g.tgw)
			if err != nil {
				t.Fatalf("read %s: %v", g.tgw, err)
			}
			want, err := os.ReadFile(g.svg)
			if err != nil {
				t.Fatalf("read %s: %v", g.svg, err)
			}
			want = bytes.TrimSuffix(want, []byte("\n"))
			got := []byte(renderASMMust(t, string(src), 0, &scheme.Light))
			if !bytes.Equal(got, want) {
				t.Fatalf("golden SVG mismatch for %s:\n%s", g.name, diffSummary(want, got))
			}
		})
	}
}

func TestParityAgainstRustReference(t *testing.T) {
	root := repoRoot(t)
	rustBin := findRustBinary(root)
	if rustBin == "" {
		t.Skip("Rust reference binary not built (set TGW_RUST_REF or run cargo build --release)")
	}

	type target struct {
		name string
		tgw  string
	}
	targets := []target{
		{name: "fixtures/asm", tgw: filepath.Join(root, "tests", "fixtures", "asm.tgw")},
		{name: "examples/asm", tgw: filepath.Join(root, "examples", "asm.tgw")},
	}

	asmDir := filepath.Join(root, "tests", "fixtures", "asm")
	entries, err := os.ReadDir(asmDir)
	if err != nil {
		t.Fatalf("readdir %s: %v", asmDir, err)
	}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".tgw") {
			continue
		}
		stem := strings.TrimSuffix(entry.Name(), ".tgw")
		targets = append(targets, target{
			name: "fixtures/asm/" + stem,
			tgw:  filepath.Join(asmDir, entry.Name()),
		})
	}

	if len(targets) < 22 {
		t.Fatalf("expected >= 22 ASM parity targets, got %d", len(targets))
	}

	tmpDir := t.TempDir()
	for _, tc := range targets {
		t.Run(tc.name, func(t *testing.T) {
			srcBytes, err := os.ReadFile(tc.tgw)
			if err != nil {
				t.Fatalf("read %s: %v", tc.tgw, err)
			}
			chart, perr := Parse(string(srcBytes))
			if perr != nil {
				t.Fatalf("Parse(%s): %v", tc.tgw, perr)
			}
			scene := ComputeLayout(chart)

			runRust := func(args ...string) []byte {
				outPath := filepath.Join(tmpDir, "out.tmp")
				allArgs := append(append([]string{}, args...), tc.tgw, "-o", outPath)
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

			// 1. Compact SVG (minus CLI trailing '\n').
			gotSVG, werr := Write(chart, scene, nil, 0, &scheme.Light)
			if werr != nil {
				t.Fatalf("Write(indent=0): %v", werr)
			}
			wantSVG := bytes.TrimSuffix(runRust(), []byte("\n"))
			if !bytes.Equal(gotSVG, wantSVG) {
				t.Fatalf("SVG mismatch for %s:\n%s", tc.name, diffSummary(wantSVG, gotSVG))
			}

			// 2. Indented SVG (indent=2).
			gotIndent2, werr := Write(chart, scene, nil, 2, &scheme.Light)
			if werr != nil {
				t.Fatalf("Write(indent=2): %v", werr)
			}
			wantIndent2 := runRust("--indent", "2")
			if !bytes.Equal(gotIndent2, wantIndent2) {
				t.Fatalf("indent2 SVG mismatch for %s:\n%s", tc.name, diffSummary(wantIndent2, gotIndent2))
			}

			// 3. Canonical .tgw conversion.
			gotConvert := []byte(Format(chart))
			wantConvert := runRust("--convert")
			if !bytes.Equal(gotConvert, wantConvert) {
				t.Fatalf("convert.tgw mismatch for %s:\ngot:\n%s\nwant:\n%s", tc.name, gotConvert, wantConvert)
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

	chart, err := Parse(handshakeSource)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	scene := ComputeLayout(chart)
	// Small preallocated buffer must grow cleanly in one shot without corrupting output.
	smallOut, werr := Write(chart, scene, make([]byte, 0, 64), 0, &scheme.Light)
	if werr != nil {
		t.Fatalf("Write small buf: %v", werr)
	}
	wantOut, _ := Write(chart, scene, nil, 0, &scheme.Light)
	if !bytes.Equal(smallOut, wantOut) {
		t.Fatalf("small-buffer output differs")
	}

	// Retained warm-buffer Write must do 0 allocations.
	buf := make([]byte, 0, cap(smallOut))
	allocs := testing.AllocsPerRun(20, func() {
		var e *errs.Error
		buf, e = Write(chart, scene, buf[:0], 0, &scheme.Light)
		if e != nil {
			t.Fatal(e)
		}
	})
	if allocs != 0 {
		t.Fatalf("retained Write allocated %.1f times, want 0", allocs)
	}
}

func TestASMComplexRoutingAndErrorFormatting(t *testing.T) {
	// Complex multi-state routing with mixed forward/backward/self-loop/cond branches.
	src := `@asm
a:
  ? c1
    0 ? c2
      0 b
      1 c
    1 ? c3
      0 (o1) d
      1 (o2) a
b:
  ? c4
    0 d
    1 a
c:
  ? c5
    0 a
    1 b
d:
  ? c6
    0 b
    1 c
`
	first := renderASMMust(t, src, 0, &scheme.Light)
	for i := 0; i < 20; i++ {
		if got := renderASMMust(t, src, 0, &scheme.Light); got != first {
			t.Fatalf("non-deterministic ASM routing on iteration %d", i)
		}
	}
	// Raw quote formatting in duplicate/unknown state errors (no Go %q escaping).
	if _, err := Parse("@asm\n\"a\\\"b\":\n  > \"a\\\"b\"\n\"a\\\"b\":\n"); err == nil || err.Message != `duplicate state "a"b"` {
		t.Fatalf("unexpected duplicate state error: %v", err)
	}
	if _, err := Parse("@asm\na:\n  > \"x\\\"y\"\n"); err == nil || err.Message != `unknown state "x"y"; states are a` {
		t.Fatalf("unexpected unknown state error: %v", err)
	}
}

func diffSummary(want, got []byte) string {
	n := min(len(want), len(got))
	for i := 0; i < n; i++ {
		if want[i] != got[i] {
			lo := max(0, i-40)
			hiW := min(len(want), i+60)
			hiG := min(len(got), i+60)
			return fmt.Sprintf("first diff at byte %d (want len=%d, got len=%d)\nwant: %q\ngot : %q",
				i, len(want), len(got), want[lo:hiW], got[lo:hiG])
		}
	}
	return fmt.Sprintf("length mismatch: want len=%d, got len=%d", len(want), len(got))
}

func assertIntegerGeometry(t *testing.T, name, svg string) {
	t.Helper()
	for _, token := range strings.Split(svg, "<rect ")[1:] {
		tag := strings.SplitN(token, ">", 2)[0]
		for _, key := range []string{`x="`, `y="`, `width="`, `height="`} {
			parts := strings.SplitN(tag, key, 2)
			if len(parts) < 2 {
				continue
			}
			num := strings.SplitN(parts[1], `"`, 2)[0]
			if _, err := strconv.ParseInt(num, 10, 64); err != nil {
				t.Fatalf("%s non-integer %s%s", name, key, num)
			}
		}
	}
	for _, token := range strings.Split(svg, "<polygon ")[1:] {
		tag := strings.SplitN(token, ">", 2)[0]
		parts := strings.SplitN(tag, `points="`, 2)
		if len(parts) < 2 {
			continue
		}
		pts := strings.SplitN(parts[1], `"`, 2)[0]
		for _, pair := range strings.Fields(pts) {
			for _, num := range strings.Split(pair, ",") {
				if _, err := strconv.ParseInt(num, 10, 64); err != nil {
					t.Fatalf("%s non-integer polygon point %s", name, num)
				}
			}
		}
	}
}

func assertWellFormedSVG(t *testing.T, name, svg string) {
	t.Helper()
	if !strings.HasPrefix(svg, "<svg ") {
		t.Fatalf("%s does not start with <svg ", name)
	}
	if !strings.HasSuffix(svg, "</svg>") {
		t.Fatalf("%s does not end with </svg>", name)
	}
	if !strings.Contains(svg, `viewBox="0 0 `) {
		t.Fatalf("%s missing viewBox", name)
	}
	ids := make(map[string]struct{})
	rest := svg
	for {
		idx := strings.Index(rest, `id="`)
		if idx < 0 {
			break
		}
		rest = rest[idx+4:]
		end := strings.IndexByte(rest, '"')
		if end < 0 {
			t.Fatalf("%s malformed id attribute", name)
		}
		id := rest[:end]
		if _, dup := ids[id]; dup {
			t.Fatalf("%s duplicate id %s", name, id)
		}
		ids[id] = struct{}{}
	}
	rest = svg
	for {
		idx := strings.Index(rest, `url(#`)
		if idx < 0 {
			break
		}
		rest = rest[idx+5:]
		end := strings.IndexAny(rest, `"')`)
		if end < 0 {
			t.Fatalf("%s malformed url(#...)", name)
		}
		id := rest[:end]
		if _, ok := ids[id]; !ok {
			t.Fatalf("%s unresolved #%s", name, id)
		}
	}
}

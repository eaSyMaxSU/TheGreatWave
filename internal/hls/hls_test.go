package hls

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

const scaledSchedule = `@hls
@title Scaled sum of products

0:
  + a b -> s0
  + c d -> s1
  * e f -> p
1:
  * s0 s1 -> m
2:
  + m p -> t
3:
  / t n -> y !3
4:
5:
`

func renderToString(t *testing.T, source string, indent uint8, s *scheme.Scheme) string {
	t.Helper()
	sched, err := Parse(source)
	if err != nil {
		t.Fatalf("Parse failed: %v\nsource:\n%s", err, source)
	}
	scene := ComputeLayout(sched)
	out, err := Write(sched, scene, nil, indent, s)
	if err != nil {
		t.Fatalf("Write failed: %v", err)
	}
	return string(out)
}

func repoRoot(t *testing.T) string {
	t.Helper()
	return filepath.Join("..", "..")
}

func TestCanonicalFormExtendsDividerAndDropsUnitLatency(t *testing.T) {
	sched, err := Parse(scaledSchedule)
	if err != nil {
		t.Fatalf("Parse(scaledSchedule): %v", err)
	}
	if sched.CycleCount != 6 {
		t.Fatalf("CycleCount = %d, want 6", sched.CycleCount)
	}
	formatted := Format(sched)
	if formatted != scaledSchedule {
		t.Fatalf("Format mismatch:\ngot:\n%s\nwant:\n%s", formatted, scaledSchedule)
	}
	reparsed, err := Parse(formatted)
	if err != nil {
		t.Fatalf("re-Parse: %v", err)
	}
	if Format(reparsed) != scaledSchedule {
		t.Fatalf("Format(re-Parse) not idempotent")
	}
}

func TestWiderIndentCanonicalizes(t *testing.T) {
	source := `@hls
@title Scaled sum of products

0:
    + a b -> s0
    + c d -> s1
    * e f -> p
1:
    * s0 s1 -> m
2:
    + m p -> t
3:
    / t n -> y !3
`
	sched, err := Parse(source)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if got := Format(sched); got != scaledSchedule {
		t.Fatalf("Format mismatch:\ngot:\n%s\nwant:\n%s", got, scaledSchedule)
	}
}

func TestCommentsStayWithTheirLines(t *testing.T) {
	source := `# chart
@hls # kind
# heading
@title Scaled sum of products

# first
0: # edge
  # add
  + a b -> s0
`
	sched, err := Parse(source)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	text := Format(sched)
	for _, want := range []string{
		"# chart\n@hls # kind\n",
		"# heading\n@title Scaled sum of products\n",
		"# first\n0: # edge\n",
		"# add\n  + a b -> s0\n",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("missing %q in:\n%s", want, text)
		}
	}
	// Format idempotence with comments.
	reparsed, err := Parse(text)
	if err != nil {
		t.Fatalf("re-Parse: %v", err)
	}
	if got := Format(reparsed); got != text {
		t.Fatalf("Format not idempotent:\ngot:\n%s\nwant:\n%s", got, text)
	}
}

func TestSameCycleDuplicateAndEarlyUseAreErrors(t *testing.T) {
	if _, err := Parse("@hls\n0:\n  + a b -> s\n  + s c -> t\n"); err == nil ||
		!strings.Contains(err.Message, "not ready") || !strings.Contains(err.Message, "results are") {
		t.Fatalf("expected not ready error, got %v", err)
	}

	if _, err := Parse("@hls\n0:\n  + a b -> s\n1:\n  + c d -> s\n"); err == nil ||
		!strings.Contains(err.Message, "duplicate result") {
		t.Fatalf("expected duplicate result error, got %v", err)
	}

	if _, err := Parse("@hls\n0:\n  + a -> -> s\n"); err == nil ||
		!strings.Contains(err.Message, "unknown operand") {
		t.Fatalf("expected unknown operand error, got %v", err)
	}

	if _, err := Parse("@hls\n1:\n  + a b -> s\n0:\n  + s c -> t\n"); err == nil ||
		!strings.Contains(err.Message, "must increase") {
		t.Fatalf("expected must increase error, got %v", err)
	}
}

func TestCapsAreErrors(t *testing.T) {
	var many strings.Builder
	many.WriteString("@hls\n0:\n")
	for i := 0; i < 33; i++ {
		fmt.Fprintf(&many, "  + a b -> s%d\n", i)
	}
	if _, err := Parse(many.String()); err == nil || !strings.Contains(err.Message, "32") {
		t.Fatalf("expected 32-op cycle cap error, got %v", err)
	}

	var ops strings.Builder
	ops.WriteString("@hls\n")
	for i := 0; i < 257; i++ {
		fmt.Fprintf(&ops, "%d:\n  + a b -> s%d\n", i, i)
	}
	if _, err := Parse(ops.String()); err == nil ||
		(!strings.Contains(err.Message, "64") && !strings.Contains(err.Message, "256")) {
		t.Fatalf("expected cap error, got %v", err)
	}

	if _, err := Parse("@hls\n60:\n  / a b -> y !8\n"); err == nil || !strings.Contains(err.Message, "64") {
		t.Fatalf("expected 64-cycle overflow error, got %v", err)
	}
}

func crosses(points []draw.Point, unit Unit) bool {
	pts := slices.Clone(points)
	pts[0].Y += 3
	for i := 0; i+1 < len(pts); i++ {
		a, b := pts[i], pts[i+1]
		x0, x1 := min(a.X, b.X)-1, max(a.X, b.X)+1
		y0, y1 := min(a.Y, b.Y)-1, max(a.Y, b.Y)+1
		if x1 > unit.X+1 && x0 < unit.X+unit.W-1 && y1 > unit.Y+1 && y0 < unit.Y+unit.H-1 {
			return true
		}
	}
	return false
}

func TestDividerCoversThreeBandsAndWiresStayOutOfCards(t *testing.T) {
	source := `@hls
@title Scaled sum of products

0:
  + a b -> s0
  + c d -> s1
  * e f -> p
1:
  * s0 s1 -> m
2:
  + m p -> t
3:
  / t n -> y !3
`
	sched, err := Parse(source)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	scene := ComputeLayout(sched)
	if sched.CycleCount != 6 {
		t.Fatalf("CycleCount = %d, want 6", sched.CycleCount)
	}
	var divider *Unit
	for i := range scene.Units {
		if scene.Units[i].Expr == "t \u00f7 n" {
			divider = &scene.Units[i]
			break
		}
	}
	if divider == nil {
		t.Fatalf("divider unit not found")
	}
	if len(divider.Stages) != 2 {
		t.Fatalf("divider stages = %d, want 2", len(divider.Stages))
	}
	if divider.Y+divider.H != scene.Bands[5].Y+padTop+BoxH {
		t.Fatalf("divider bottom = %d, want %d", divider.Y+divider.H, scene.Bands[5].Y+padTop+BoxH)
	}
	if scene.Bands[0].Counts != [3]uint32{2, 1, 0} {
		t.Fatalf("band 0 counts = %v, want [2 1 0]", scene.Bands[0].Counts)
	}
	if scene.Bands[1].Counts != [3]uint32{0, 1, 0} {
		t.Fatalf("band 1 counts = %v, want [0 1 0]", scene.Bands[1].Counts)
	}
	for cycle := 3; cycle < 6; cycle++ {
		if scene.Bands[cycle].Counts != [3]uint32{0, 0, 1} {
			t.Fatalf("band %d counts = %v, want [0 0 1]", cycle, scene.Bands[cycle].Counts)
		}
	}
	if len(scene.Wires) != 5 {
		t.Fatalf("wires = %d, want 5", len(scene.Wires))
	}
	for _, wire := range scene.Wires {
		for _, unit := range scene.Units {
			if crosses(wire.Points, unit) {
				t.Fatalf("wire %+v crosses unit %+v", wire, unit)
			}
		}
	}
	var pWire *Wire
	for i := range scene.Wires {
		if scene.Wires[i].Kind == KindMul && len(scene.Wires[i].Points) > 4 {
			pWire = &scene.Wires[i]
			break
		}
	}
	if pWire == nil {
		t.Fatalf("expected p to ride a lane")
	}
	laneX := pWire.Points[2].X
	regCount := 0
	for _, mark := range scene.Registers {
		if mark.Kind == KindMul && (mark.X == laneX || mark.X == pWire.Tip.X) {
			regCount++
		}
	}
	if regCount != 2 {
		t.Fatalf("p register count = %d, want 2", regCount)
	}
	if len(scene.Tags) != 1 || scene.Tags[0].Text != "y" {
		t.Fatalf("tags = %+v, want [y]", scene.Tags)
	}
}

func TestWiresReachOrderedOperandsAcrossMultiCycleCards(t *testing.T) {
	sched, err := Parse(`@hls
0:
  * raw factor -> product !2
  + a b -> bias
1:
  - bias 1 -> corrected
2:
  / corrected product -> ratio !2
4:
  - ratio bias -> result
`)
	if err != nil {
		t.Fatal(err)
	}
	scene := ComputeLayout(sched)
	left := map[string]draw.Point{}
	right := map[string]draw.Point{}
	output := map[string]draw.Point{}
	for _, u := range scene.Units {
		left[u.Result] = draw.Point{X: u.X + u.W/3, Y: u.Y}
		right[u.Result] = draw.Point{X: u.X + 2*u.W/3, Y: u.Y}
		output[u.Result] = draw.Point{X: u.X + u.W/2, Y: u.Y + u.H - 2}
	}
	// Bias fans out to opposite operand slots, skipping the busy divider.
	want := map[draw.Point]draw.Point{
		left["corrected"]: output["bias"],
		left["ratio"]:     output["corrected"],
		right["ratio"]:    output["product"],
		left["result"]:    output["ratio"],
		right["result"]:   output["bias"],
	}
	for _, wire := range scene.Wires {
		pts := wire.Points
		if from, ok := want[wire.Tip]; !ok || len(pts) < 2 || pts[0] != from {
			t.Fatalf("unexpected wire %+v; remaining inputs: %v", wire, want)
		}
		delete(want, wire.Tip)
		prev, end := pts[len(pts)-2], pts[len(pts)-1]
		if prev.X != end.X || prev.Y >= end.Y || end.X != wire.Tip.X || end.Y != wire.Tip.Y-6 {
			t.Fatalf("wire does not descend into its arrowhead: %+v", wire)
		}
		for _, unit := range scene.Units {
			if crosses(pts, unit) {
				t.Fatalf("wire %+v crosses %q", wire, unit.Result)
			}
		}
	}
	if len(want) != 0 {
		t.Fatalf("unconnected inputs: %v", want)
	}
}

func TestDependencyBesideBusyDivider(t *testing.T) {
	for _, cycle := range []string{"1", "3"} {
		sched, err := Parse("@hls\n0:\n  + a b -> left\n  / c d -> busy !3\n  * e f -> right\n" + cycle + ":\n  - right left -> difference\n")
		if err != nil {
			t.Fatal(err)
		}
		scene := ComputeLayout(sched)
		if len(scene.Wires) != 2 || scene.Blocked != 0 {
			t.Fatalf("cycle %s: expected two visible dependencies", cycle)
		}
		consumer := scene.Units[3]
		for _, wire := range scene.Wires {
			producer := scene.Units[2] // right feeds the subtraction's left operand
			if wire.Tip.X == consumer.X+2*consumer.W/3 {
				producer = scene.Units[0]
			}
			if wire.Points[0].X != producer.X+producer.W/2 {
				t.Fatalf("cycle %s: wrong producer at %v", cycle, wire.Tip)
			}
			for _, unit := range scene.Units {
				if crosses(wire.Points, unit) {
					t.Fatalf("cycle %s: wire %v runs behind %s", cycle, wire.Points, unit.Result)
				}
			}
		}
	}
}

func TestLanesNeverShareARun(t *testing.T) {
	source := "@hls\n0:\n  + a b -> x\n  + c d -> y\n  + e f -> z\n1:\n  + g h -> q\n3:\n  + x y -> u\n  * z q -> v\n"
	sched, err := Parse(source)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	scene := ComputeLayout(sched)
	type vrun struct {
		x, y0, y1 int64
		wireIdx   int
	}
	var runs []vrun
	for idx, wire := range scene.Wires {
		for i := 0; i+1 < len(wire.Points); i++ {
			a, b := wire.Points[i], wire.Points[i+1]
			if a.X == b.X && a.Y != b.Y {
				runs = append(runs, vrun{a.X, min(a.Y, b.Y), max(a.Y, b.Y), idx})
			}
		}
	}
	for i, a := range runs {
		for _, b := range runs[i+1:] {
			sameNet := scene.Wires[a.wireIdx].Points[0] == scene.Wires[b.wireIdx].Points[0]
			if a.x == b.x && !sameNet {
				if !(a.y1 <= b.y0 || b.y1 <= a.y0) {
					t.Fatalf("overlapping runs %+v and %+v", a, b)
				}
			}
		}
	}
	for _, wire := range scene.Wires {
		for _, unit := range scene.Units {
			if crosses(wire.Points, unit) {
				t.Fatalf("wire %+v crosses unit %+v", wire, unit)
			}
		}
	}
}

func assertIntegerGeometry(t *testing.T, svg, name string) {
	t.Helper()
	for _, part := range strings.Split(svg, "<rect ")[1:] {
		tag := strings.SplitN(part, ">", 2)[0]
		for _, key := range []string{`x="`, `y="`, `width="`, `height="`} {
			idx := strings.Index(tag, key)
			if idx < 0 {
				continue
			}
			rest := tag[idx+len(key):]
			num := strings.SplitN(rest, `"`, 2)[0]
			if _, err := strconv.ParseInt(num, 10, 64); err != nil {
				t.Fatalf("%s non-integer %s%s: %v", name, key, num, err)
			}
		}
	}
	for _, part := range strings.Split(svg, "<polygon ")[1:] {
		tag := strings.SplitN(part, ">", 2)[0]
		idx := strings.Index(tag, `points="`)
		if idx < 0 {
			continue
		}
		rest := tag[idx+len(`points="`):]
		pts := strings.SplitN(rest, `"`, 2)[0]
		for _, pair := range strings.Fields(pts) {
			for _, num := range strings.Split(pair, ",") {
				if _, err := strconv.ParseInt(num, 10, 64); err != nil {
					t.Fatalf("%s non-integer polygon point %s: %v", name, num, err)
				}
			}
		}
	}
}

func TestHLSEdgeCasesRenderAndRoundTrip(t *testing.T) {
	root := repoRoot(t)
	dir := filepath.Join(root, "tests", "fixtures", "hls")
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("ReadDir(%s): %v", dir, err)
	}
	var paths []string
	for _, entry := range entries {
		if !entry.IsDir() && strings.HasSuffix(entry.Name(), ".tgw") {
			paths = append(paths, filepath.Join(dir, entry.Name()))
		}
	}
	slices.Sort(paths)
	if len(paths) < 12 {
		t.Fatalf("expected >= 12 fixtures, got %d", len(paths))
	}

	readFile := func(p string) string {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatalf("ReadFile(%s): %v", p, err)
		}
		return string(b)
	}

	one := renderToString(t, readFile(filepath.Join(dir, "one.tgw")), 0, &scheme.Light)
	schedule := renderToString(t, readFile(filepath.Join(root, "examples", "hls.tgw")), 0, &scheme.Light)

	for _, path := range paths {
		source := readFile(path)
		name := strings.TrimSuffix(filepath.Base(path), ".tgw")
		sched, parseErr := Parse(source)
		if parseErr != nil {
			t.Fatalf("%s: Parse: %v", name, parseErr)
		}
		scene := ComputeLayout(sched)
		svgBytes, writeErr := Write(sched, scene, nil, 0, &scheme.Light)
		if writeErr != nil {
			t.Fatalf("%s: Write: %v", name, writeErr)
		}
		svg := string(svgBytes)
		if !strings.Contains(svg, `class="tgw hls"`) {
			t.Fatalf("%s missing tgw hls class", name)
		}
		if !strings.Contains(svg, `translate(8,8)`) {
			t.Fatalf("%s missing translate(8,8)", name)
		}
		if strings.Contains(svg, `<g><rect`) {
			t.Fatalf("%s unexpected label pill", name)
		}
		assertIntegerGeometry(t, svg, name)

		converted := Format(sched)
		if got := renderToString(t, converted, 0, &scheme.Light); got != svg {
			t.Fatalf("%s Format round-trip SVG mismatch", name)
		}
		reparsed, reErr := Parse(converted)
		if reErr != nil {
			t.Fatalf("%s re-Parse: %v", name, reErr)
		}
		if Format(reparsed) != converted {
			t.Fatalf("%s Format not idempotent", name)
		}

		crlf := strings.ReplaceAll(source, "\n", "\r\n")
		if got := renderToString(t, crlf, 0, &scheme.Light); got != svg {
			t.Fatalf("%s CRLF mismatch", name)
		}

		// Render dark theme reusing the same parsed schedule and layout scene,
		// and verify reused dirty buffer is cleared.
		darkBuf := []byte("stale output")
		darkBytes, darkErr := Write(sched, scene, darkBuf, 0, &scheme.Dark)
		if darkErr != nil {
			t.Fatalf("%s dark Write: %v", name, darkErr)
		}
		dark := string(darkBytes)
		if !strings.Contains(dark, scheme.Dark.Paper) {
			t.Fatalf("%s dark missing Paper fill", name)
		}
		if strings.Count(dark, "<rect ") != strings.Count(svg, "<rect ") {
			t.Fatalf("%s dark rect count %d != light %d", name, strings.Count(dark, "<rect "), strings.Count(svg, "<rect "))
		}
		// Ensure light re-render after dark wasn't polluted by dark scheme.
		lightAgain, _ := Write(sched, scene, nil, 0, &scheme.Light)
		if string(lightAgain) != svg {
			t.Fatalf("%s scene mutated by dark Write", name)
		}
	}

	if got := renderToString(t, readFile(filepath.Join(dir, "comments.tgw")), 0, &scheme.Light); got != one {
		t.Fatalf("comments.tgw != one.tgw")
	}
	if got := renderToString(t, readFile(filepath.Join(dir, "wide.tgw")), 0, &scheme.Light); got != schedule {
		t.Fatalf("wide.tgw != examples/hls.tgw")
	}
	divider := renderToString(t, readFile(filepath.Join(dir, "divider.tgw")), 0, &scheme.Light)
	if !strings.Contains(divider, ">\u00f71</text>") {
		t.Fatalf("divider missing ÷1: %s", divider)
	}
	if !strings.Contains(schedule, ">+2</text>") || !strings.Contains(schedule, ">3 cycles</text>") {
		t.Fatalf("examples/hls missing expected labels")
	}

	mixed := renderToString(t, readFile(filepath.Join(dir, "const.tgw")), 0, &scheme.Light)
	if !strings.Contains(mixed, ">\u2212</text>") || !strings.Contains(mixed, ">raw \u2212 pivot</text>") {
		t.Fatalf("const.tgw missing subtraction glyphs")
	}
	for _, count := range []string{"±2", "±1", "±0"} {
		if strings.Count(mixed, fmt.Sprintf(">%s</text>", count)) != 1 {
			t.Fatalf("const.tgw expected 1 count %s", count)
		}
	}
}

func TestHLSEdgeCasesAreErrors(t *testing.T) {
	cases := []struct {
		source string
		needle string
	}{
		{"@hls extra\n", "@hls takes no arguments"},
		{"@hls\n  0:\n", "column 0"},
		{"@hls\n@end\n", "@end is not used"},
		{"@hls\n@nope\n", "unknown directive"},
		{"@hls\n0:\n  + a b -> s\n@title later\n", "directives belong before"},
		{"@hls\n0:\n  + a b -> s\n  + s c -> t\n", "not ready"},
		{"@hls\n0:\n  + a b -> s\n1:\n  + c d -> s\n", "duplicate result"},
		{"@hls\n0:\n  + a -> -> s\n", "unknown operand"},
		{"@hls\n0:\n  - a - -> s\n", "unknown operand"},
		{"@hls\n0:\n  % a b -> s\n", "operators are +, -, *, /"},
		{"@hls\n1:\n  + a b -> s\n0:\n  + c d -> t\n", "must increase"},
		{"@hls\n60:\n  / a b -> y !8\n", "64"},
		{"@hls\n1:\n  + a b -> s !4294967295\n", "64"},
		{"", "@hls takes no arguments"},
		{"not_hls\n", "an HLS schedule starts with @hls"},
		{"@hls\n@title a\n@title b\n", "duplicate @title"},
		{"@hls\n@footer a\n@footer b\n", "duplicate @footer"},
		{"@hls\n@hls\n", "@hls is already started"},
		{"@hls\n@asm\n", "@asm is not used"},
		{"@hls\n  + a b -> s\n", "operator belongs to a cycle"},
		{"@hls\n01:\n", "leading zeros"},
		{"@hls\n0:\n  + a b -> s !0\n", "positive integer"},
		{"@hls\n0:\n  + a b -> s !01\n", "positive integer"},
		{"@hls\n0:\n  + a b -> s !99999999999999999999\n", "positive integer"},
		{"@hls\n0:\n  + a b -> s foo\n", "expected !N latency"},
		{"@hls\n0:\n  + \"\" b -> s\n", "operand needs a name"},
		{"@hls\n0:\n  + a b -> \"\"\n", "result needs a name"},
		{"@hls\n0:\n  + a b -> !1\n", "result needs a name"},
		{"@hls\n0:\n  + a b => s\n", "expected -> before the result"},
		{"@hls\n0:\n  +a b -> s\n", "operator needs two operands"},
		{"@hls\n0:\n  + s c -> s\n", "not ready until cycle 1"},
	}

	for _, tc := range cases {
		_, err := Parse(tc.source)
		if err == nil {
			t.Fatalf("%q: expected error containing %q, got nil", tc.source, tc.needle)
		}
		if !strings.Contains(err.Message, tc.needle) {
			t.Fatalf("%q: got %q, want substring %q", tc.source, err.Message, tc.needle)
		}
		if err.Offset > len(tc.source) {
			t.Fatalf("%q: offset %d > len %d", tc.source, err.Offset, len(tc.source))
		}
	}

	// BOM offset tracking.
	bomSrc := "\ufeff@hls\n0:\n  + a b -> s\n  + s c -> t\n"
	_, bomErr := Parse(bomSrc)
	if bomErr == nil || bomErr.Offset < 3 {
		t.Fatalf("expected BOM-adjusted offset >= 3, got %v", bomErr)
	}

	if _, err := Parse("@hls\n63:\n  + a b -> s\n"); err != nil {
		t.Fatalf("cycle 63 should succeed: %v", err)
	}

	var wide strings.Builder
	wide.WriteString("@hls\n0:\n")
	for i := 0; i < 33; i++ {
		fmt.Fprintf(&wide, "  + a b -> s%d\n", i)
	}
	if _, err := Parse(wide.String()); err == nil || !strings.Contains(err.Message, "32") {
		t.Fatalf("expected 32 error, got %v", err)
	}

	var deep strings.Builder
	deep.WriteString("@hls\n")
	for cycle := 0; cycle < 64; cycle++ {
		fmt.Fprintf(&deep, "%d:\n", cycle)
	}
	deep.WriteString("64:\n")
	if _, err := Parse(deep.String()); err == nil || !strings.Contains(err.Message, "64") {
		t.Fatalf("expected 64 error, got %v", err)
	}

	var many strings.Builder
	many.WriteString("@hls\n")
	for i := 0; i < 257; i++ {
		if i%8 == 0 {
			fmt.Fprintf(&many, "%d:\n", i/8)
		}
		fmt.Fprintf(&many, "  + a b -> s%d\n", i)
	}
	if _, err := Parse(many.String()); err == nil || !strings.Contains(err.Message, "256") {
		t.Fatalf("expected 256 error, got %v", err)
	}
}

func TestUnicodeWidthsAndEmptyTitleFooter(t *testing.T) {
	src := "@hls\n@title\n@footer 周期调度 🌊\n0:\n  + 时钟 10 -> \"结果 1\"\n"
	sched, err := Parse(src)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if !sched.HasTitle || sched.Title != "" {
		t.Fatalf("expected HasTitle=true with empty title, got %+v", sched)
	}
	if !sched.HasFooter || sched.Footer != "周期调度 🌊" {
		t.Fatalf("unexpected footer: %+v", sched)
	}
	scene := ComputeLayout(sched)
	if scene.TitleAt.Y != 20 {
		t.Fatalf("TitleAt.Y = %d, want 20", scene.TitleAt.Y)
	}
	svg, wErr := Write(sched, scene, nil, 0, &scheme.Light)
	if wErr != nil {
		t.Fatalf("Write: %v", wErr)
	}
	if !strings.Contains(string(svg), `<title id="`) || strings.Contains(string(svg), ">HLS schedule</title>") {
		t.Fatalf("empty @title should keep empty <title>, got %s", string(svg))
	}
	if !strings.Contains(string(svg), ">周期调度 🌊</text>") {
		t.Fatalf("missing unicode footer in svg")
	}
	formatted := Format(sched)
	reparsed, err := Parse(formatted)
	if err != nil {
		t.Fatalf("re-Parse: %v", err)
	}
	if Format(reparsed) != formatted {
		t.Fatalf("Unicode Format not idempotent:\ngot:\n%s\nwant:\n%s", Format(reparsed), formatted)
	}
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

func TestReferenceOutputParity(t *testing.T) {
	root := repoRoot(t)

	// Always verify committed examples/hls.svg.
	exSource, err := os.ReadFile(filepath.Join(root, "examples", "hls.tgw"))
	if err != nil {
		t.Fatalf("read examples/hls.tgw: %v", err)
	}
	exExpected, err := os.ReadFile(filepath.Join(root, "examples", "hls.svg"))
	if err != nil {
		t.Fatalf("read examples/hls.svg: %v", err)
	}
	exExpected = bytes.TrimSuffix(exExpected, []byte("\n"))
	exGot := []byte(renderToString(t, string(exSource), 0, &scheme.Light))
	if !bytes.Equal(exGot, exExpected) {
		t.Fatalf("examples/hls.svg mismatch (got %d bytes, want %d bytes)", len(exGot), len(exExpected))
	}

	rustBin := findRustBinary(root)
	if rustBin == "" {
		t.Skip("Rust reference binary not built (set TGW_RUST_REF or run cargo build --release)")
	}

	type target struct {
		srcRel string
		name   string
	}
	targets := []target{
		{filepath.Join("examples", "hls.tgw"), "examples/hls"},
		{filepath.Join("tests", "fixtures", "hls.tgw"), "tests/fixtures/hls"},
	}
	hlsDir := filepath.Join(root, "tests", "fixtures", "hls")
	entries, err := os.ReadDir(hlsDir)
	if err != nil {
		t.Fatalf("ReadDir(%s): %v", hlsDir, err)
	}
	for _, entry := range entries {
		if !entry.IsDir() && strings.HasSuffix(entry.Name(), ".tgw") {
			stem := strings.TrimSuffix(entry.Name(), ".tgw")
			targets = append(targets, target{
				filepath.Join("tests", "fixtures", "hls", entry.Name()),
				"tests/fixtures/hls/" + stem,
			})
		}
	}

	tmpDir := t.TempDir()
	for _, tgt := range targets {
		t.Run(tgt.name, func(t *testing.T) {
			srcPath := filepath.Join(root, tgt.srcRel)
			srcBytes, err := os.ReadFile(srcPath)
			if err != nil {
				t.Fatalf("read source %s: %v", tgt.srcRel, err)
			}
			sched, parseErr := Parse(string(srcBytes))
			if parseErr != nil {
				t.Fatalf("Parse(%s): %v", tgt.srcRel, parseErr)
			}
			scene := ComputeLayout(sched)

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

			// 1. Compact SVG (minus CLI trailing \n).
			wantSVG := bytes.TrimSuffix(runRust(), []byte("\n"))
			gotSVG, writeErr := Write(sched, scene, nil, 0, &scheme.Light)
			if writeErr != nil {
				t.Fatalf("Write(indent=0): %v", writeErr)
			}
			if !bytes.Equal(gotSVG, wantSVG) {
				t.Fatalf("SVG mismatch for %s (got %d, want %d)", tgt.name, len(gotSVG), len(wantSVG))
			}

			// 2. Indented SVG (indent=2).
			wantIndent2 := runRust("--indent", "2")
			gotIndent2, writeErr := Write(sched, scene, nil, 2, &scheme.Light)
			if writeErr != nil {
				t.Fatalf("Write(indent=2): %v", writeErr)
			}
			if !bytes.Equal(gotIndent2, wantIndent2) {
				t.Fatalf("indent2.svg mismatch for %s (got %d, want %d)", tgt.name, len(gotIndent2), len(wantIndent2))
			}

			// 3. Canonical .tgw output.
			wantConv := runRust("--convert")
			gotConv := []byte(Format(sched))
			if !bytes.Equal(gotConv, wantConv) {
				t.Fatalf("convert.tgw mismatch for %s:\ngot:\n%q\nwant:\n%q",
					tgt.name, string(gotConv), string(wantConv))
			}
		})
	}
}

func TestHLSErrorRawQuotingParity(t *testing.T) {
	// Regression test for Rust src/hls.rs raw `"{...}"` formatting (no Go %q escaping).
	cases := []struct {
		source string
		want   string
	}{
		{"@hls\n0:\n  \\ a b -> s\n", `unknown operator "\"; operators are +, -, *, /`},
		{"@hls\n0:\n  \"\" a b -> s\n", `unknown operator """; operators are +, -, *, /`},
		{"@hls\n0:\n  + !a\\b c -> s\n", `unknown operand "!a\b"; results are none`},
		{"@hls\n0:\n  + a b -> \"x\\\"y\"\n1:\n  + c d -> \"x\\\"y\"\n", `duplicate result "x"y"`},
		{"@hls\n0:\n  + a b -> \"x\\\"y\"\n  + \"x\\\"y\" c -> t\n", `result "x"y" is not ready until cycle 1; results are x"y`},
	}
	for _, tc := range cases {
		_, err := Parse(tc.source)
		if err == nil {
			t.Fatalf("%q: expected error %q, got nil", tc.source, tc.want)
		}
		if err.Message != tc.want {
			t.Fatalf("%q:\ngot : %q\nwant: %q", tc.source, err.Message, tc.want)
		}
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

	sched, err := Parse(scaledSchedule)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	scene := ComputeLayout(sched)
	smallOut, werr := Write(sched, scene, make([]byte, 0, 64), 0, &scheme.Light)
	if werr != nil {
		t.Fatalf("Write small buf: %v", werr)
	}
	wantOut, _ := Write(sched, scene, nil, 0, &scheme.Light)
	if !bytes.Equal(smallOut, wantOut) {
		t.Fatalf("small-buffer output differs")
	}

	// Retained warm-buffer Write must do 0 allocations (guards against numArr heap escape).
	buf := make([]byte, 0, cap(smallOut))
	allocs := testing.AllocsPerRun(20, func() {
		var e *errs.Error
		buf, e = Write(sched, scene, buf[:0], 0, &scheme.Light)
		if e != nil {
			t.Fatal(e)
		}
	})
	if allocs != 0 {
		t.Fatalf("retained Write allocated %.1f times, want 0", allocs)
	}
}

func TestHLSBoundaryAndConstEdgeCases(t *testing.T) {
	// Cycle 0 with latency 64 fills exactly 64 cycles (boundary max).
	sched, err := Parse("@hls\n0:\n  / a b -> y !64\n")
	if err != nil {
		t.Fatalf("0 + !64 should succeed: %v", err)
	}
	if sched.CycleCount != 64 {
		t.Fatalf("CycleCount = %d, want 64", sched.CycleCount)
	}
	// -0 is Const(0), -01 and i64 overflow 9223372036854775808 are Names, MinInt64 is Const.
	s2, err := Parse("@hls\n0:\n  + -0 -01 -> s0\n  - 9223372036854775808 -9223372036854775808 -> s1\n")
	if err != nil {
		t.Fatalf("const edge parse failed: %v", err)
	}
	if !s2.Ops[0].Left.IsConst || s2.Ops[0].Left.Const != 0 {
		t.Fatalf("-0 -> %+v, want Const(0)", s2.Ops[0].Left)
	}
	if s2.Ops[0].Right.IsConst || s2.Ops[0].Right.Name != "-01" {
		t.Fatalf("-01 -> %+v, want Name(-01)", s2.Ops[0].Right)
	}
	if s2.Ops[1].Left.IsConst || s2.Ops[1].Left.Name != "9223372036854775808" {
		t.Fatalf("overflow -> %+v, want Name", s2.Ops[1].Left)
	}
	if !s2.Ops[1].Right.IsConst || s2.Ops[1].Right.Const != -9223372036854775808 {
		t.Fatalf("MinInt64 -> %+v, want Const(MinInt64)", s2.Ops[1].Right)
	}
	// Format twice idempotence and SVG equivalence.
	fmt1 := Format(s2)
	s2re, err := Parse(fmt1)
	if err != nil || Format(s2re) != fmt1 {
		t.Fatalf("const edge format not idempotent: err=%v", err)
	}
	if renderToString(t, fmt1, 0, &scheme.Light) != renderToString(t, "@hls\n0:\n  + -0 -01 -> s0\n  - 9223372036854775808 -9223372036854775808 -> s1\n", 0, &scheme.Light) {
		t.Fatalf("const edge SVG differs after Format")
	}
}

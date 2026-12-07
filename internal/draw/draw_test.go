package draw

import (
	"strings"
	"testing"

	"github.com/eaSyMaxSU/TheGreatWave/scheme"
)

func roundedString(points []Point, radius int64) string {
	return string(appendRounded(nil, points, radius))
}

func TestCornersRoundAndBranchesAreDotted(t *testing.T) {
	d := roundedString([]Point{{0, 0}, {0, 10}, {20, 10}}, 4)
	if d != "M0 0L0 6Q0 10 4 10L20 10" {
		t.Fatalf("rounded = %q", d)
	}
	short := roundedString([]Point{{0, 0}, {0, 10}, {2, 10}, {2, 20}}, 4)
	if !strings.Contains(short, "Q0 10 1 10") {
		t.Fatalf("short rounded = %q", short)
	}

	tee := Junctions([][]Point{
		{{10, 0}, {10, 10}, {0, 10}, {0, 20}},
		{{10, 0}, {10, 10}, {30, 10}, {30, 20}},
	})
	if len(tee) != 1 || tee[0] != (Point{10, 10}) {
		t.Fatalf("tee junctions = %v", tee)
	}

	along := Junctions([][]Point{
		{{0, 0}, {0, 10}, {10, 10}, {10, 20}},
		{{0, 0}, {0, 10}, {30, 10}, {30, 20}},
	})
	if len(along) != 1 || along[0] != (Point{10, 10}) {
		t.Fatalf("along junctions = %v", along)
	}

	if got := Junctions([][]Point{{{0, 0}, {0, 10}, {10, 10}}}); len(got) != 0 {
		t.Fatalf("expected no junctions on corner, got %v", got)
	}

	gotSimp := Simplify([]Point{{0, 0}, {0, 5}, {0, 9}, {0, 9}, {4, 9}})
	wantSimp := []Point{{0, 0}, {0, 9}, {4, 9}}
	if len(gotSimp) != len(wantSimp) {
		t.Fatalf("Simplify len = %d, want %d (%v)", len(gotSimp), len(wantSimp), gotSimp)
	}
	for i := range wantSimp {
		if gotSimp[i] != wantSimp[i] {
			t.Fatalf("Simplify[%d] = %v, want %v", i, gotSimp[i], wantSimp[i])
		}
	}
}

func TestBeginFinishAndPrimitives(t *testing.T) {
	var out []byte
	out, offsets := Begin(out, "tgw asm", 120, 80, 8, Point{104, 64}, "A & B", "desc", &scheme.Light)
	out = Framed(out, 10, 10, 40, 20, 4, scheme.Light.GateInk, scheme.Light.GateFill)
	out = Heading(out, "Title", Point{50, 14}, 15, "")
	out = Wire(out, []Point{{0, 0}, {10, 0}, {10, 10}}, 4, scheme.Light.Wire)
	out = Finish(out, offsets, 0)
	s := string(out)
	if !strings.HasPrefix(s, `<svg xmlns="http://www.w3.org/2000/svg" class="tgw asm"`) {
		t.Fatalf("unexpected svg start: %s", s)
	}
	if !strings.HasSuffix(s, `</g></svg>`) {
		t.Fatalf("unexpected svg end: %s", s)
	}
	if !strings.Contains(s, "tgw-") || !strings.Contains(s, "A &amp; B") {
		t.Fatalf("missing scoped id or escaped title: %s", s)
	}
	if Snap(0) != 0 || Snap(1) != 4 || Snap(4) != 4 || Snap(5) != 8 || Snap(-3) != 0 {
		t.Fatalf("unexpected Snap behavior")
	}
	if Measure("clock", 12, false) <= 0 || Measure("clock", 12, true) < Measure("clock", 12, false) {
		t.Fatalf("unexpected Measure behavior")
	}
}

func TestWireExponentialGrowthAndLongPaths(t *testing.T) {
	// Regression test for linear O(N^2) buffer growth in writeWireSimplified:
	// appending 200 wires from a nil slice must do logarithmic (<= 16) allocations.
	pts := []Point{{0, 0}, {0, 20}, {40, 20}, {40, 40}}
	allocs := testing.AllocsPerRun(20, func() {
		var out []byte
		for i := 0; i < 200; i++ {
			out = Wire(out, pts, 4, scheme.Light.Wire)
		}
		if len(out) == 0 {
			t.Fatal("empty wire output")
		}
	})
	if allocs > 20 {
		t.Fatalf("200 sequential Wire calls took %.0f allocs (expected logarithmic <= 20)", allocs)
	}

	// Wire with > 16 points exercises heap Simplify path.
	longPts := make([]Point, 0, 25)
	for i := 0; i < 25; i++ {
		if i%2 == 0 {
			longPts = append(longPts, Point{int64(i * 10), int64(i * 10)})
		} else {
			longPts = append(longPts, Point{int64((i - 1) * 10), int64((i + 1) * 10)})
		}
	}
	got := string(Wire(nil, longPts, 4, "#000"))
	if !strings.HasPrefix(got, `<path d="M0 0`) || !strings.HasSuffix(got, `stroke-linejoin="round"/>`) {
		t.Fatalf("unexpected long wire: %s", got)
	}

	// Degenerate wires (< 2 distinct points) emit nothing.
	if out := Wire(nil, []Point{{5, 5}, {5, 5}}, 4, "#000"); len(out) != 0 {
		t.Fatalf("degenerate wire emitted %q", out)
	}
}

func TestJunctionsOverlapAndDeterminism(t *testing.T) {
	// Overlapping horizontal runs merge cleanly; T-junction endpoints meeting
	// merged runs are reported in deterministic sorted (X, Y) order.
	got := Junctions([][]Point{
		{{0, 10}, {20, 10}},
		{{10, 10}, {30, 10}},
		{{20, 10}, {20, 20}},
		{{10, 0}, {10, 10}},
	})
	want := []Point{{10, 10}, {20, 10}}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("Junctions = %v, want %v", got, want)
	}

	// Non-branching net stays completely stack-allocated (0 allocs).
	corner := [][]Point{{{0, 0}, {0, 10}, {10, 10}}}
	allocs := testing.AllocsPerRun(50, func() {
		if dots := Junctions(corner); len(dots) != 0 {
			t.Fatalf("unexpected corner junction: %v", dots)
		}
	})
	if allocs != 0 {
		t.Fatalf("non-branching Junctions took %.0f allocs, want 0", allocs)
	}
}

package scheme

import "testing"

func TestLightAndDarkTokens(t *testing.T) {
	if Light.Paper != "#fff" || Light.Ink != "#000" || Light.InkFull != "#000000" {
		t.Fatalf("unexpected Light base tokens: %+v", Light)
	}
	if Dark.Paper != "#10151f" || Dark.Ink != "#e7edf4" || Dark.InkFull != "#e7edf4" {
		t.Fatalf("unexpected Dark base tokens: %+v", Dark)
	}
	if Light.Fault != "#F00" || Dark.Fault != "#ff6b6b" {
		t.Fatalf("unexpected Fault tokens: light=%q dark=%q", Light.Fault, Dark.Fault)
	}
}

func TestBusAndMark(t *testing.T) {
	cases := []struct {
		n    uint8
		want string
	}{
		{0, Light.BusPlain},
		{2, Light.BusPlain},
		{3, Light.Bus3},
		{4, Light.Bus4},
		{5, Light.Bus5},
		{6, Light.Bus6},
		{7, Light.Bus7},
		{8, Light.Bus8},
		{9, Light.Bus9},
		{10, Light.BusPlain},
	}
	for _, tc := range cases {
		if got := Light.Bus(tc.n); got != tc.want {
			t.Errorf("Light.Bus(%d) = %q, want %q", tc.n, got, tc.want)
		}
	}

	markCases := []struct {
		sym  byte
		want string
	}{
		{'1', Dark.InkFull},
		{'2', Dark.Mark2},
		{'3', Dark.Mark3},
		{'4', Dark.Mark4},
		{'5', Dark.Mark5},
		{'6', Dark.Mark6},
		{'7', Dark.Mark7},
		{'8', Dark.Mark8},
		{'9', Dark.InkFull},
		{'.', Dark.InkFull},
	}
	for _, tc := range markCases {
		if got := Dark.Mark(tc.sym); got != tc.want {
			t.Errorf("Dark.Mark(%q) = %q, want %q", tc.sym, got, tc.want)
		}
	}

	custom := Light
	custom.Paper = "#fafafa"
	if custom.Paper != "#fafafa" || Light.Paper != "#fff" {
		t.Fatalf("custom scheme copy mutated Light")
	}

	var nilScheme *Scheme
	if got := nilScheme.Bus(3); got != Light.Bus3 {
		t.Fatalf("nil.Bus(3) = %q, want %q", got, Light.Bus3)
	}
	if got := nilScheme.Mark('2'); got != Light.Mark2 {
		t.Fatalf("nil.Mark('2') = %q, want %q", got, Light.Mark2)
	}
}

// Package scheme defines color palettes for rendered SVG diagrams.
//
// Light is the default palette. Dark repaints the same roles for dark surfaces.
package scheme

// Scheme holds named colors for one appearance. Paint fields are the exact
// tokens written into SVG attributes.
type Scheme struct {
	Name string

	// Page, gap knockout, label pills, and gap backdrops.
	Paper string
	// Strokes written as "#000".
	Ink string
	// Strokes written as "#000000". A different token from Ink.
	InkFull string
	// Default text on the root <svg>.
	Text string
	// Signal names.
	Label string
	// Brackets, edges, and arrowheads.
	Bracket string
	// Group captions.
	Muted string
	// Tick labels.
	Tick string

	HatchFill string
	HatchLine string
	Grid      string
	// An edge shape the renderer does not recognize.
	Fault string

	BusPlain string
	Bus3     string
	Bus4     string
	Bus5     string
	Bus6     string
	Bus7     string
	Bus8     string
	Bus9     string

	Mark2 string
	Mark3 string
	Mark4 string
	Mark5 string
	Mark6 string
	Mark7 string
	Mark8 string

	// Drop shadow under schedule and netlist cards, painted at low opacity.
	Shadow string
	// Every other cycle band in a schedule.
	Band string
	// Clock edges and dividers.
	Rule string
	// Counts of zero, and other text that should recede.
	Quiet string

	// Adder, multiplier, and divider cards: border and wires, then fill.
	AddInk  string
	AddFill string
	MulInk  string
	MulFill string
	DivInk  string
	DivFill string

	// Gate bodies.
	GateInk  string
	GateFill string
	// Netlist wires.
	Wire string
	// Primary inputs and tie-offs, then live-outs.
	InInk   string
	InFill  string
	OutInk  string
	OutFill string
}

// Light is the default light palette.
var Light = Scheme{
	Name:      "default light",
	Paper:     "#fff",
	Ink:       "#000",
	InkFull:   "#000000",
	Text:      "#0f172a",
	Label:     "#334155",
	Bracket:   "#0041c4",
	Muted:     "#475569",
	Tick:      "#64748b",
	HatchFill: "#f1f5f9",
	HatchLine: "#94a3b8",
	Grid:      "#cbd5e1",
	Fault:     "#F00",
	BusPlain:  "#ffffff",
	Bus3:      "#ffffb4",
	Bus4:      "#ffe0b9",
	Bus5:      "#b9e0ff",
	Bus6:      "#ccfdfe",
	Bus7:      "#cdfdc5",
	Bus8:      "#f0c1fb",
	Bus9:      "#f5c2c0",
	Mark2:     "#e90000",
	Mark3:     "#3edd00",
	Mark4:     "#0074cd",
	Mark5:     "#ff15db",
	Mark6:     "#af9800",
	Mark7:     "#00864f",
	Mark8:     "#a076ff",
	Shadow:    "#0f172a",
	Band:      "#f8fafc",
	Rule:      "#cbd5e1",
	Quiet:     "#b6c2d1",
	AddInk:    "#2563eb",
	AddFill:   "#eff6ff",
	MulInk:    "#7c3aed",
	MulFill:   "#f5f3ff",
	DivInk:    "#ea580c",
	DivFill:   "#fff7ed",
	GateInk:   "#4f46e5",
	GateFill:  "#eef2ff",
	Wire:      "#475569",
	InInk:     "#0d9488",
	InFill:    "#f0fdfa",
	OutInk:    "#e11d48",
	OutFill:   "#fff1f2",
}

// Dark provides the same roles as Light for dark backgrounds.
var Dark = Scheme{
	Name:      "default dark",
	Paper:     "#10151f",
	Ink:       "#e7edf4",
	InkFull:   "#e7edf4",
	Text:      "#f8fafc",
	Label:     "#d5dee8",
	Bracket:   "#7eb6ff",
	Muted:     "#c5d0dc",
	Tick:      "#a8b6c7",
	HatchFill: "#1e293b",
	HatchLine: "#7d8da3",
	Grid:      "#3d4d63",
	Fault:     "#ff6b6b",
	BusPlain:  "#4b5d73",
	Bus3:      "#7a7034",
	Bus4:      "#7a5438",
	Bus5:      "#2f5d80",
	Bus6:      "#2a686a",
	Bus7:      "#2f6840",
	Bus8:      "#68407a",
	Bus9:      "#7a403e",
	Mark2:     "#ff6b6b",
	Mark3:     "#7aef45",
	Mark4:     "#5eb0ff",
	Mark5:     "#ff6be6",
	Mark6:     "#f0d060",
	Mark7:     "#3dce8c",
	Mark8:     "#c4b5fd",
	Shadow:    "#000000",
	Band:      "#161d2a",
	Rule:      "#334155",
	Quiet:     "#4b5a6e",
	AddInk:    "#60a5fa",
	AddFill:   "#14223d",
	MulInk:    "#a78bfa",
	MulFill:   "#221a3f",
	DivInk:    "#fb923c",
	DivFill:   "#33200f",
	GateInk:   "#818cf8",
	GateFill:  "#1b1f3f",
	Wire:      "#94a3b8",
	InInk:     "#2dd4bf",
	InFill:    "#0f2a2a",
	OutInk:    "#fb7185",
	OutFill:   "#361722",
}

// Bus returns the fill color for bus state n (3..9), defaulting to BusPlain.
func (s *Scheme) Bus(n uint8) string {
	if s == nil {
		s = &Light
	}
	switch n {
	case 3:
		return s.Bus3
	case 4:
		return s.Bus4
	case 5:
		return s.Bus5
	case 6:
		return s.Bus6
	case 7:
		return s.Bus7
	case 8:
		return s.Bus8
	case 9:
		return s.Bus9
	default:
		return s.BusPlain
	}
}

// Mark returns the color of an over/under mark. Anything other than '2'-'8'
// returns InkFull.
func (s *Scheme) Mark(symbol byte) string {
	if s == nil {
		s = &Light
	}
	switch symbol {
	case '2':
		return s.Mark2
	case '3':
		return s.Mark3
	case '4':
		return s.Mark4
	case '5':
		return s.Mark5
	case '6':
		return s.Mark6
	case '7':
		return s.Mark7
	case '8':
		return s.Mark8
	default:
		return s.InkFull
	}
}

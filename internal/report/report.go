// Package report holds the coordinate-free contract shared by diagram engines.
package report

// Facts describes the source, not a simulation of the circuit. Only the
// collections for the diagram's kind are populated.
type Facts struct {
	Window     *Window     `json:"window,omitempty"`
	Lanes      []Lane      `json:"lanes,omitempty"`
	Edges      []Edge      `json:"edges,omitempty"`
	States     []State     `json:"states,omitempty"`
	Operations []Operation `json:"operations,omitempty"`
	Gates      []Gate      `json:"gates,omitempty"`
	Omitted    bool        `json:"omitted,omitempty"`
}

// Window is the visible half-open interval in cycles.
type Window struct {
	Start float64 `json:"start"`
	End   float64 `json:"end"`
	Scale int32   `json:"scale"`
}

// Lane keeps transition symbols and node positions in native notation.
type Lane struct {
	Name   string   `json:"name"`
	Wave   string   `json:"wave,omitempty"`
	Path   string   `json:"path,omitempty"`
	Period float64  `json:"period"`
	Phase  float64  `json:"phase"`
	Nodes  string   `json:"nodes,omitempty"`
	Data   []string `json:"data,omitempty"`
}

type Edge struct {
	From  string `json:"from"`
	To    string `json:"to"`
	Shape string `json:"shape"`
	Label string `json:"label,omitempty"`
}

type State struct {
	Name    string   `json:"name"`
	Outputs []string `json:"outputs,omitempty"`
	Exits   []Exit   `json:"exits,omitempty"`
}

// Exit is a complete path to a state. An unconditional link has no tests.
type Exit struct {
	Tests  []Test `json:"tests,omitempty"`
	Target string `json:"target"`
}

type Test struct {
	Condition string `json:"condition"`
	Value     int    `json:"value"`
	Output    string `json:"output,omitempty"`
}

type Operation struct {
	Operator string `json:"operator"`
	Left     string `json:"left"`
	Right    string `json:"right"`
	Result   string `json:"result"`
	Start    uint32 `json:"start"`
	Latency  uint32 `json:"latency"`
	Readable uint32 `json:"readable"`
}

// Gate names the mux pins explicitly. Other gates list inputs in source order.
type Gate struct {
	Kind    string   `json:"kind"`
	Output  string   `json:"output"`
	Inputs  []string `json:"inputs,omitempty"`
	Select  string   `json:"select,omitempty"`
	Data0   string   `json:"data0,omitempty"`
	Data1   string   `json:"data1,omitempty"`
	LiveOut bool     `json:"liveOut"`
}

// Builder limits records and variable-length text independently. Never shorten
// a name or a transition: a clipped value could describe a different diagram.
type Builder struct {
	Facts
	records, bytes int
}

func (b *Builder) Take(size int) bool {
	if b.records >= 32 || size > 4096-b.bytes {
		b.Omitted = true
		return false
	}
	b.records++
	b.bytes += size
	return true
}

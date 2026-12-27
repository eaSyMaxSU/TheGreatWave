// Package guide keeps the CLI and MCP quick starts in sync.
package guide

// Examples contains four independent, renderable .tgw documents.
const Examples = `@wvf
clk: p... ; node=.a.b
ack: 0.1.
@edge a->b setup

@asm
idle:
  ? start
    0 idle
    1 (req=1) run
run:
  > idle

@hls
0:
  * a b -> p !2
2:
  + p c -> y

@gtl
mux sel a b -> y
`

package main

import (
	"os"

	"github.com/eaSyMaxSU/TheGreatWave"
	"github.com/eaSyMaxSU/TheGreatWave/internal/cli"
)

func main() {
	os.Exit(cli.RunOS(cli.Runner{
		Version: tgw.Version,
		RenderOpts: func(src string, out []byte, indent uint8) ([]byte, error) {
			err := tgw.RenderOpts(src, &out, indent)
			return out, err
		},
		ToTGW: tgw.ToTGW,
	}))
}

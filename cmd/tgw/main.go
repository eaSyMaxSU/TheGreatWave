package main

import (
	"os"

	"github.com/eaSyMaxSU/TheGreatWave"
	"github.com/eaSyMaxSU/TheGreatWave/internal/cli"
)

func main() {
	os.Exit(cli.RunOS(cli.Runner{
		Version:      tgw.Version,
		RenderThemed: tgw.RenderThemed,
		ToTGW:        tgw.ToTGW,
		Check:        tgw.Check,
	}))
}

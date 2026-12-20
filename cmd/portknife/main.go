package main

import (
	"os"

	"github.com/FrozenAil/PortKnife/internal/cli"
)

func main() {
	os.Exit(cli.Run(os.Args[1:]))
}

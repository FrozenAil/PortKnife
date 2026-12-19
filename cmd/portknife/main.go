package main

import (
	"os"

	"github.com/portknife/portknife/internal/cli"
)

func main() {
	os.Exit(cli.Run(os.Args[1:]))
}

// Command realism-bench is the Realism-Bench v1.0 Zero-Asset Procedural Reality Benchmark CLI.
package main

import (
	"os"

	"automagik.si/lmark/internal/cli"
)

// Version is injected at build time via -ldflags "-X main.Version=x.y.z".
var Version = "dev"

func main() {
	cli.Main("realism-bench", Version, os.Args)
}

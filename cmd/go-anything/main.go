// Command go-anything ports an app to Go piece by piece, checked against the original's
// recorded behavior at every step.
package main

import (
	"os"

	"github.com/boracomet/go-anything/internal/cli"
)

func main() {
	os.Exit(cli.Execute())
}

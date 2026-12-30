// The GoDDD template was initialized for a B/S server. Morpho is a local
// Wails desktop app instead; the default package never starts an HTTP listener.
package main

import (
	"fmt"
	"os"
)

func main() {
	fmt.Fprintln(os.Stderr, "Morpho: use cmd/morpho-desktop/build.sh to build the local desktop application.")
	os.Exit(1)
}

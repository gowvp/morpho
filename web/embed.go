package webassets

import (
	"embed"
	"io/fs"
)

// Build the React application before producing a desktop binary.
// The tracked dist/.gitkeep permits compiling non-UI tests in a clean checkout.
//
//go:embed all:dist
var embedded embed.FS

var FS = assets()

func assets() fs.FS {
	root, err := fs.Sub(embedded, "dist")
	if err != nil {
		panic(err)
	}
	return root
}

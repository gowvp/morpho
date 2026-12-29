//go:build !darwin && !linux

package desktop

import "os"

func openSelected(path string) (*os.File, error) { return os.Open(path) }

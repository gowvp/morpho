//go:build darwin || linux

package desktop

import (
	"os"

	"golang.org/x/sys/unix"
)

// Avoid following a substituted symlink or blocking on a substituted pipe.
// The descriptor identity is checked against the selected file by the caller.
func openSelected(path string) (*os.File, error) {
	fd, err := unix.Open(path, unix.O_RDONLY|unix.O_CLOEXEC|unix.O_NOFOLLOW|unix.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	return os.NewFile(uintptr(fd), path), nil
}

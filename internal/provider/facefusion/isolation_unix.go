//go:build darwin || linux

package facefusion

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"runtime"
	"syscall"
	"time"
)

func isolatedCommand(ctx context.Context, path string, args []string) (*exec.Cmd, error) {
	var command string
	var isolation []string
	switch runtime.GOOS {
	case "darwin":
		command = "/usr/bin/sandbox-exec"
		isolation = []string{"-p", "(version 1) (allow default) (deny network*)"}
	case "linux":
		// Only system installed bubblewrap, never silently install or fall back
		// to the non-isolated executable. Kernel namespace support is checked
		// by the actual help probe under this wrapper.
		command = "/usr/bin/bwrap"
		if _, e := os.Stat(command); e != nil {
			command = "/bin/bwrap"
		}
		isolation = []string{"--unshare-net", "--bind", "/", "/", "--dev", "/dev", "--proc", "/proc", "--die-with-parent", "--"}
	}
	if st, e := os.Stat(command); e != nil || !st.Mode().IsRegular() || st.Mode().Perm()&0111 == 0 {
		return nil, errors.New("未找到可用离线沙箱；不启用FaceFusion")
	}
	isolation = append(isolation, path)
	isolation = append(isolation, args...)
	cmd := exec.CommandContext(ctx, command, isolation...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		if e := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL); errors.Is(e, syscall.ESRCH) {
			return os.ErrProcessDone
		} else {
			return e
		}
	}
	cmd.WaitDelay = 2 * time.Second
	return cmd, nil
}

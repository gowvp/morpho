//go:build !darwin && !linux

package facefusion

import (
	"context"
	"errors"
	"os/exec"
)

func isolatedCommand(context.Context, string, []string) (*exec.Cmd, error) {
	return nil, errors.New("该平台尚未验证离线沙箱；不启用FaceFusion")
}

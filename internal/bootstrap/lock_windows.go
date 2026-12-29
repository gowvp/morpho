//go:build windows

package bootstrap

import (
	"errors"
	"golang.org/x/sys/windows"
	"os"
	"path/filepath"
)

func lockDataDir(dir string) (func(), error) {
	f, e := os.OpenFile(filepath.Join(dir, "studio.lock"), os.O_CREATE|os.O_RDWR, 0600)
	if e != nil {
		return nil, errors.New("无法建立实例锁")
	}
	h := windows.Handle(f.Fd())
	var ov windows.Overlapped
	if e = windows.LockFileEx(h, windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY, 0, 1, 0, &ov); e != nil {
		f.Close()
		return nil, errors.New("此素材库已由另一个AIGC Studio实例使用")
	}
	return func() { _ = windows.UnlockFileEx(h, 0, 1, 0, &ov); _ = f.Close() }, nil
}

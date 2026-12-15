//go:build windows

package sysservice

import (
	"os"
	"path/filepath"
)

func isRoot() bool { return false }

func installPrivilegedFile(src, dst string, mode os.FileMode, runner Runner) error {
	raw, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	return os.WriteFile(dst, raw, mode)
}

func shareDirWithUser(dir, username string) error { return nil }

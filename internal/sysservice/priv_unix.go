//go:build !windows

package sysservice

import (
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strconv"
	"syscall"
)

func isRoot() bool { return os.Geteuid() == 0 }

func installPrivilegedFile(src, dst string, mode os.FileMode, runner Runner) error {
	if isRoot() {
		raw, err := os.ReadFile(src)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return err
		}
		tmp := dst + ".tmp-" + strconv.Itoa(os.Getpid())
		if err := os.WriteFile(tmp, raw, mode); err != nil {
			return err
		}
		if err := os.Rename(tmp, dst); err != nil {
			_ = os.Remove(tmp)
			return err
		}
		return nil
	}
	raw, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err == nil {
		if err := os.WriteFile(dst, raw, mode); err == nil {
			return nil
		}
	}
	_, err = runner.Run("install", "-m", fmt.Sprintf("%o", mode), src, dst)
	return err
}

func shareDirWithUser(dir, username string) error {
	if !isRoot() || dir == "" || username == "" || username == "root" {
		return nil
	}
	u, err := user.Lookup(username)
	if err != nil {
		return err
	}
	uid, err := strconv.Atoi(u.Uid)
	if err != nil {
		return err
	}
	gid, err := strconv.Atoi(u.Gid)
	if err != nil {
		return err
	}
	if st, err := os.Stat(dir); err != nil {
		return nil
	} else if st.Mode()&os.ModeDir == 0 {
		return nil
	}
	_ = os.Chown(dir, uid, gid)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		_ = os.Chown(filepath.Join(dir, e.Name()), uid, gid)
	}
	return nil
}

// compile-time reference so syscall stays imported on unix builds if needed later.
var _ = syscall.Geteuid
var _ = exec.LookPath

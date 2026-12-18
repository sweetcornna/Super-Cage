//go:build !windows

package host

import (
	"errors"
	"os"
	"syscall"
)

func protectPrivate(path string, dir bool) error {
	mode := os.FileMode(0600)
	if dir {
		mode = 0700
	}
	return os.Chmod(path, mode)
}

const privateOpenFlags = syscall.O_NOFOLLOW | syscall.O_NONBLOCK

func checkOpenedPrivate(_ *os.File, info os.FileInfo) error { return checkPrivate("", info) }

func checkPrivate(_ string, info os.FileInfo) error {
	if info.Sys().(*syscall.Stat_t).Uid != uint32(os.Geteuid()) {
		return errors.New("private record is not owned by the current user")
	}
	if info.Mode().Perm()&0077 != 0 {
		return errors.New("private record is accessible to other users")
	}
	return nil
}

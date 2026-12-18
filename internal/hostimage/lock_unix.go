//go:build !windows

package hostimage

import (
	"os"
	"syscall"

	"golang.org/x/sys/unix"
)

func lockDownload(file *os.File) error {
	return unix.Flock(int(file.Fd()), unix.LOCK_EX|unix.LOCK_NB)
}

const partialOpenFlags = unix.O_NOFOLLOW | unix.O_NONBLOCK

func singleLink(_ *os.File, info os.FileInfo) bool {
	return info.Sys().(*syscall.Stat_t).Nlink == 1
}

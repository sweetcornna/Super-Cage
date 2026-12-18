//go:build linux || darwin

package containerenv

import (
	"errors"
	"os"
	"syscall"

	"golang.org/x/sys/unix"
)

// The engine bind-mounts resolv.conf. Keep its inode and only truncate
// after confirming that the opened file is still the one we inspected.
func writeResolver(path string) error {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		return errors.New("容器 DNS 配置必须是普通文件")
	}
	f, err := os.OpenFile(path, os.O_WRONLY|unix.O_NONBLOCK|unix.O_NOFOLLOW, 0)
	if err != nil {
		return err
	}
	opened, err := f.Stat()
	if err == nil && (!os.SameFile(info, opened) || opened.Sys().(*syscall.Stat_t).Nlink != 1) {
		err = errors.New("容器 DNS 配置文件已更改或存在多个链接")
	}
	if err == nil {
		err = f.Truncate(0)
	}
	if err == nil {
		_, err = f.WriteString("nameserver " + GatewayIP + "\noptions timeout:2 attempts:2\n")
	}
	return errors.Join(err, f.Close())
}

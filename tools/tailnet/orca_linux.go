package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/tailscale/netlink"
	"golang.org/x/sys/unix"
)

func orcaProcess(pid int) (string, uint64) {
	boot, err := os.ReadFile("/proc/sys/kernel/random/boot_id")
	var st unix.Stat_t
	if err != nil || unix.Stat(filepath.Join("/proc", strconv.Itoa(pid)), &st) != nil {
		return "", 0
	}
	return strings.TrimSpace(string(boot)), st.Ino
}

func managedOrca(ip string) (orcaTarget, bool) {
	home, err := os.UserHomeDir()
	if err != nil {
		return orcaTarget{}, false
	}
	data, err := os.ReadFile(filepath.Join(home, ".local/share/cage/orca/runtime.json"))
	var target orcaTarget
	if err != nil || json.Unmarshal(data, &target) != nil || target.BindMode != "tailscale" ||
		target.BindIP != ip || target.Backend != orcaBackend || target.Port < 1024 || target.Port > 65535 || target.PID <= 0 {
		return orcaTarget{}, false
	}
	// 同一进程号可能在重启或进程退出后复用。
	boot, ino := orcaProcess(target.PID)
	if boot == "" || ino == 0 || boot != target.BootID || ino != target.ProcIno {
		return orcaTarget{}, false
	}
	// 核对监听套接字的所有者和文件描述符。
	sockets, err := netlink.SocketDiagTCP(unix.AF_INET)
	if err != nil {
		return orcaTarget{}, false
	}
	for _, s := range sockets {
		if s.State != unix.BPF_TCP_LISTEN || int(s.UID) != os.Getuid() || s.ID.Source.String() != orcaBackend || int(s.ID.SourcePort) != target.Port {
			continue
		}
		want := fmt.Sprintf("socket:[%d]", s.INode)
		if ownsOrcaSocket(target.PID, want) {
			if boot, ino := orcaProcess(target.PID); boot == target.BootID && ino == target.ProcIno {
				return target, true
			}
		}
	}
	return orcaTarget{}, false
}

func hasOrcaSocket(proc, want string) bool {
	dir := filepath.Join(proc, "fd")
	files, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	for _, f := range files {
		if link, err := os.Readlink(filepath.Join(dir, f.Name())); err == nil && link == want {
			return true
		}
	}
	return false
}

func ownsOrcaSocket(pid int, want string) bool {
	proc := filepath.Join("/proc", strconv.Itoa(pid))
	if hasOrcaSocket(proc, want) {
		return true
	}
	// Orca 1.4.316 由 CLI 启动同一 Node 程序的服务子进程。
	// 只接受托管进程组内、使用相同可执行文件的直接子进程。
	parent, err := os.Stat(filepath.Join(proc, "exe"))
	if err != nil {
		return false
	}
	paths, err := filepath.Glob(filepath.Join(proc, "task", "*", "children"))
	if err != nil {
		return false
	}
	for _, path := range paths {
		children, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		for _, id := range strings.Fields(string(children)) {
			child, err := strconv.Atoi(id)
			if err != nil || child <= 0 {
				continue
			}
			group, err := unix.Getpgid(child)
			if err != nil || group != pid {
				continue
			}
			dir := filepath.Join("/proc", id)
			exe, err := os.Stat(filepath.Join(dir, "exe"))
			if err == nil && os.SameFile(parent, exe) && hasOrcaSocket(dir, want) {
				return true
			}
		}
	}
	return false
}

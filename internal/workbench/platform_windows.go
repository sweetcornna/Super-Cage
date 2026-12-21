package workbench

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"

	"github.com/sylvinus/agent-vm/internal/controlclient"
	"golang.org/x/sys/windows"
)

func lockController(f *os.File) error        { return controlclient.Lock(f) }
func unlockController(f *os.File) error      { return controlclient.Unlock(f) }
func controllerLockContended(err error) bool { return controlclient.LockContended(err) }

// The PIDs checked here are Cage's own processes, which the same user can
// always open for limited queries. Access denied means the PID was reused by
// another account or a protected system process. Unknown failures stay
// conservative.
func processExists(pid int) bool {
	if pid <= 0 {
		return false
	}
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		return !errors.Is(err, windows.ERROR_INVALID_PARAMETER) && !errors.Is(err, windows.ERROR_ACCESS_DENIED)
	}
	defer windows.CloseHandle(h)
	var code uint32
	return windows.GetExitCodeProcess(h, &code) != nil || code == 259
}
func terminateLegacy(pid int) error {
	return errors.New("Windows 不支持接管未验证的旧版后台")
}
func detachController(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NEW_PROCESS_GROUP | windows.CREATE_NO_WINDOW}
}
func sshExecutable() string {
	exe, _ := os.Executable()
	bundled := filepath.Join(filepath.Dir(exe), "runtime", "openssh", "ssh.exe")
	if st, err := os.Stat(bundled); err == nil && st.Mode().IsRegular() {
		return bundled
	}
	// Source tests and standalone developer builds can use Windows' official
	// optional client. Do not search a project-controlled PATH for ssh.exe.
	return filepath.Join(os.Getenv("SystemRoot"), "System32", "OpenSSH", "ssh.exe")
}
func sshEnvironment() []string {
	// OpenSSH needs Windows system directories but must not inherit keys,
	// SSH_AUTH_SOCK, proxy settings or user-supplied SSH configuration.
	// Win32-OpenSSH requires ProgramData before it initializes stderr.
	// Win32-OpenSSH 通过 COMSPEC 执行 LocalCommand。限定系统解释器，避免继承用户指定的程序。
	root := os.Getenv("SystemRoot")
	return []string{
		"SystemRoot=" + root, "WINDIR=" + os.Getenv("WINDIR"), "ProgramData=" + os.Getenv("ProgramData"),
		"TEMP=" + os.TempDir(), "TMP=" + os.TempDir(), "PATH=" + filepath.Dir(sshExecutable()),
		"COMSPEC=" + filepath.Join(root, "System32", "cmd.exe"),
		"LANG=C", "LC_ALL=C", "TERM=xterm-256color",
	}
}
func defaultKeyboard() string { return "native" }

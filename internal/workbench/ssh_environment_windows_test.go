package workbench

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSSHLocalCommandUsesSystemShell(t *testing.T) {
	t.Setenv("COMSPEC", filepath.Join(t.TempDir(), "cmd.exe"))
	want := filepath.Join(os.Getenv("SystemRoot"), "System32", "cmd.exe")
	for _, entry := range sshEnvironment() {
		key, value, _ := strings.Cut(entry, "=")
		if strings.EqualFold(key, "COMSPEC") {
			if !strings.EqualFold(value, want) {
				t.Fatalf("COMSPEC = %q, want %q", value, want)
			}
			return
		}
	}
	t.Fatal("missing COMSPEC for Win32-OpenSSH LocalCommand")
}

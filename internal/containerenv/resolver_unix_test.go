//go:build linux || darwin

package containerenv

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestResolverOnlyUpdatesTheMountedFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "resolv.conf")
	const original = "nameserver 127.0.0.1\n"
	if err := os.WriteFile(path, []byte(original), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(path, path+".link"); err != nil {
		t.Fatal(err)
	}
	if writeResolver(path+".link") == nil {
		t.Fatal("followed symlink")
	}
	before, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := writeResolver(path); err != nil {
		t.Fatal(err)
	}
	after, err := os.Stat(path)
	if err != nil || !os.SameFile(before, after) {
		t.Fatal("replaced resolver mount", err)
	}
	data, err := os.ReadFile(path)
	if err != nil || !strings.HasPrefix(string(data), "nameserver "+GatewayIP+"\n") {
		t.Fatal(string(data), err)
	}
	if err := os.Link(path, path+".hardlink"); err != nil {
		t.Fatal(err)
	}
	if writeResolver(path) == nil {
		t.Fatal("wrote through a hard link")
	}
}

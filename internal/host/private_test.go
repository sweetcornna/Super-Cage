package host

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestPrivateStorageProtectsNewAndReplacedRecords(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "profile")
	if err := EnsurePrivateDir(dir); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "credential")
	if err := os.WriteFile(path, []byte("private"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := ProtectFile(path); err != nil {
		t.Fatal(err)
	}
	if err := CheckPrivateFile(path); err != nil {
		t.Fatal(err)
	}
	replacement, err := os.CreateTemp(dir, ".replacement-")
	if err != nil {
		t.Fatal(err)
	}
	if err := ProtectFile(replacement.Name()); err != nil {
		t.Fatal(err)
	}
	replacement.Close()
	if err := os.Rename(replacement.Name(), path); err != nil {
		t.Fatal(err)
	}
	if err := CheckPrivateFile(path); err != nil {
		t.Fatalf("atomic replacement lost private permissions: %v", err)
	}
	if err := CheckPrivateFile(dir); err == nil {
		t.Fatal("directory accepted as credential record")
	}
}

func TestPrivatePublicationNeverReplacesWinnerOrFollowsLink(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "record")
	data := bytes.Repeat([]byte("private"), 1024)
	if err := WriteNewPrivateFile(path, data); err != nil {
		t.Fatal(err)
	}
	if err := WriteNewPrivateFile(path, []byte("second")); !errors.Is(err, os.ErrExist) {
		t.Fatalf("second publisher: %v", err)
	}
	if got, err := ReadPrivateFile(path); err != nil || !bytes.Equal(got, data) {
		t.Fatalf("first record lost: %v", err)
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) != 1 {
		t.Fatalf("unexpected temporary files: %v, %v", files, err)
	}
	link := filepath.Join(dir, "link")
	if err := os.Symlink(path, link); err != nil {
		t.Skip(err)
	}
	if _, err := ReadPrivateFile(link); err == nil {
		t.Fatal("read private record through link")
	}
	if err := WritePrivateFile(link, []byte("replacement")); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(path); err != nil || !bytes.Equal(got, data) {
		t.Fatal("overwrote link target")
	}
}

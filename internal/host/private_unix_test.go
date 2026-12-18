//go:build !windows

package host

import (
	"os"
	"syscall"
	"testing"
)

type foreignFile struct{ os.FileInfo }

func (foreignFile) Sys() any { return &syscall.Stat_t{Uid: uint32(os.Geteuid()) + 1} }

func TestPrivateRecordRequiresOwner(t *testing.T) {
	f, err := os.CreateTemp(t.TempDir(), "private-*")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		t.Fatal(err)
	}
	if err := checkPrivate(f.Name(), foreignFile{info}); err == nil {
		t.Fatal("accepted another user's private file")
	}
}

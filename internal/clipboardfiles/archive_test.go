package clipboardfiles

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

type swappingWriter struct {
	bytes.Buffer
	swap func()
}

func (w *swappingWriter) Write(p []byte) (int, error) {
	if w.swap != nil {
		w.swap()
		w.swap = nil
	}
	return w.Buffer.Write(p)
}

func TestWriteRejectsSwappedDirectory(t *testing.T) {
	parent := t.TempDir()
	dir := filepath.Join(parent, "chosen")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "private"), []byte("secret"), 0600); err != nil {
		t.Fatal(err)
	}
	w := &swappingWriter{swap: func() {
		if err := os.Rename(dir, dir+".old"); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(outside, dir); err != nil {
			t.Skip(err)
		}
	}}
	if err := Write(w, []string{dir}); err == nil || bytes.Contains(w.Bytes(), []byte("secret")) {
		t.Fatal("walk followed replacement directory")
	}
}

func TestDirectoryArchiveRoundTrip(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "sub"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "sub", "中文"), []byte("payload"), 0600); err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	if err := Write(&b, []string{dir}); err != nil {
		t.Fatal(err)
	}
	paths, err := read(&b, func() (string, error) { return t.TempDir(), nil })
	if err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(filepath.Join(paths[0], "sub", "中文")); err != nil || string(data) != "payload" {
		t.Fatalf("%q %v", data, err)
	}
}

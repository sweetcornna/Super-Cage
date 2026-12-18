package host

import (
	"errors"
	"io"
	"os"
	"path/filepath"
)

// EnsurePrivateDir creates host-only storage and removes inherited access.
// Windows uses an explicit DACL; POSIX mode bits do not protect Windows files.
func EnsurePrivateDir(path string) error {
	if err := os.MkdirAll(path, 0700); err != nil {
		return err
	}
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Mode()&(os.ModeSymlink|os.ModeIrregular) != 0 {
		return errors.New("private storage must be a real directory")
	}
	return protectPrivate(path, true)
}

// ProtectFile restricts an existing file or local socket to the current user.
func ProtectFile(path string) error { return protectPrivate(path, false) }

// CheckPrivateFile rejects non-regular files and access by other local users.
func CheckPrivateFile(path string) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return errors.New("private record must be a regular file")
	}
	return checkPrivate(path, info)
}

// OpenPrivateFile checks the permissions of the very file the caller reads.
// Reject a link or device before opening it, and a replacement during open.
func OpenPrivateFile(path string) (*os.File, error) {
	before, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !before.Mode().IsRegular() {
		return nil, errors.New("private record must be a regular file")
	}
	f, err := os.OpenFile(path, os.O_RDONLY|privateOpenFlags, 0)
	if err != nil {
		return nil, err
	}
	opened, err := f.Stat()
	if err == nil && !os.SameFile(before, opened) {
		err = errors.New("private record changed while opening")
	}
	if err == nil {
		err = checkOpenedPrivate(f, opened)
	}
	if err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}

func ReadPrivateFile(path string) ([]byte, error) {
	f, err := OpenPrivateFile(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(f)
}

// WriteNewPrivateFile publishes a complete, protected file without replacing
// another writer's record. Link makes the destination visible in one step.
func WriteNewPrivateFile(path string, data []byte) error {
	return publishPrivateFile(path, data, os.Link)
}

// WritePrivateFile replaces a record with a complete, protected file.
func WritePrivateFile(path string, data []byte) error {
	return publishPrivateFile(path, data, os.Rename)
}

func publishPrivateFile(path string, data []byte, publish func(string, string) error) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".private-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if err = ProtectFile(f.Name()); err == nil {
		_, err = f.Write(data)
	}
	if err == nil {
		err = f.Sync()
	}
	if err = errors.Join(err, f.Close()); err != nil {
		return err
	}
	return publish(f.Name(), path)
}

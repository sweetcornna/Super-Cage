package diagnostics

import (
	"bytes"
	"os"
	"path/filepath"
)

// ImportLegacy consumes only the old Cage-owned logs. Limit reads so an old
// unbounded file cannot exhaust memory; omit a partial first line at the tail.
func (s *Store) ImportLegacy(profile string) error {
	paths := []string{"control.log", filepath.Join("proxy", "runtime.log"), filepath.Join("proxy", "validation.log"), filepath.Join("state", "setup.log")}
	for _, relative := range paths {
		path := filepath.Join(profile, relative)
		st, err := os.Lstat(path)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return err
		}
		if !st.Mode().IsRegular() {
			continue
		}
		if s.now().Sub(st.ModTime()) > s.retention {
			if err := os.Remove(path); err != nil {
				return err
			}
			continue
		}
		f, err := os.Open(path)
		if err != nil {
			return err
		}
		const limit = 256 << 10
		// Include the preceding byte so a line starting at the limit survives.
		data := make([]byte, min(st.Size(), limit+1))
		_, err = f.ReadAt(data, st.Size()-int64(len(data)))
		f.Close()
		if err != nil {
			return err
		}
		if len(data) > limit {
			_, data, _ = bytes.Cut(data, []byte{'\n'})
		}
		if err = s.Capture("legacy", "warn", bytes.NewReader(data)); err != nil {
			return err
		}
		if err = os.Remove(path); err != nil {
			return err
		}
	}
	return nil
}

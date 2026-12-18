package mounts

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	vm "github.com/sylvinus/agent-vm/internal/mounts/spec"
	"github.com/sylvinus/agent-vm/internal/paths"
	"github.com/sylvinus/agent-vm/internal/state"
)

// FileMount is a single file of ~/.agent-vm/volumes: hardlinked into a
// staging folder of its own, which is shared, then bound in place in the VM
// (BindSrc onto BindDst), so the VM never sees the file's folder.
type FileMount struct {
	Src, Staging, BindSrc, BindDst string
}

// Line is how the state folder records it, as 0.2 did.
func (f FileMount) Line() string {
	return strings.Join([]string{f.Src, f.Staging, f.BindSrc, f.BindDst}, "|")
}

// CacheOn is sshfs's cache mode asked from the shell: on with
// AGENT_VM_SSHFS_CACHE=1, never from the project. With it, a file the host
// adds, deletes or extends shows as it was for up to 20 seconds, and an
// agent writing back what it read would undo the host's change; it is off
// on the writable shares otherwise.
func CacheOn() bool { return os.Getenv("AGENT_VM_SSHFS_CACHE") == "1" }

// Shares is what Build is given.
type Shares struct {
	VM       string
	Dir      string // the project
	Writable bool   // false for --readonly, every share
	// Names are read-only on every share (none with .git left writable).
	// Every share is served by the builtin SFTP server: the one confined to
	// its folder (vm.Confined).
	Names    []string
	Entries  []Entry // see Entries
	StateDir string  // where single files are staged
	Warn     io.Writer
}

// Build is the shares of the project's VM: the project first, then the
// entries, read-only unless rw (and never writable under --readonly: a
// writable volume holding the project would be a second way to write it).
func Build(s Shares) ([]vm.Mount, []FileMount) {
	w := func(format string, a ...any) { fmt.Fprintf(s.Warn, format+"\n", a...) }
	opts := func(writable bool) *vm.SSHFS {
		o := &vm.SSHFS{SFTPDriver: "builtin", ReadonlyNames: append([]string(nil), s.Names...)}
		if writable && !CacheOn() {
			off := false
			o.Cache = &off
		}
		return o
	}
	out := []vm.Mount{{Location: s.Dir, MountPoint: paths.Guest(s.Dir), Writable: s.Writable, SSHFS: opts(s.Writable)}}
	var files []FileMount
	idx := 0
	for _, e := range s.Entries {
		src, dst := e.source(), e.Dst
		if e.physical != "" {
			if current, err := paths.Real(src); err != nil || !paths.Equal(current, src) {
				w("Warning: Mount source '%s' changed after validation, skipping.", e.Src)
				continue
			}
		}
		if dst != "" && !strings.HasPrefix(dst, "/") {
			p, ok := ProjectMountpoint(s.Dir, dst, src, s.Warn)
			if !ok {
				continue
			}
			dst = paths.Guest(p)
		}
		if isFile(src) {
			if e.Mode == "rw" {
				w("Warning: Mount entry '%s' (from ~/.agent-vm/volumes) requests rw on a file; only directories support rw. Mount the parent directory instead. Skipping.", e.Line)
				continue
			}
			dir, slot := stageDirectory(s.StateDir, s.VM, filepath.Base(e.Src), idx)
			staged := dir + "/" + filepath.Base(e.Src)
			stage := Stage
			if e.physical != "" {
				stage = stagePhysical
			}
			if dir == "" || !stage(src, staged, s.Warn) {
				w("Warning: Failed to stage '%s', skipping.", e.Src)
				continue
			}
			mp := "/tmp/.agent-vm-file-mounts/" + strconv.Itoa(idx)
			bind := dst
			if bind == "" {
				bind = paths.Guest(e.Src)
			}
			files = append(files, FileMount{Src: src, Staging: staged, BindSrc: mp + "/" + filepath.Base(e.Src), BindDst: bind})
			out = append(out, vm.Mount{Location: dir, MountPoint: mp, SSHFS: opts(false)})
			idx = slot + 1
			continue
		}
		if !isDir(src) {
			w("Warning: Mount path '%s' (from ~/.agent-vm/volumes) is not a regular file or directory, skipping.", e.Src)
			continue
		}
		writable := false
		if e.Mode == "rw" {
			if s.Writable {
				writable = true
			} else {
				w("Note: --readonly: '%s' (rw in ~/.agent-vm/volumes) is mounted read-only too.", e.Src)
			}
		}
		mp := dst
		if mp == "" {
			mp = paths.Guest(e.Src)
		}
		out = append(out, vm.Mount{Location: src, MountPoint: mp, Writable: writable, SSHFS: opts(writable)})
	}
	return out, files
}

// A single-file share exposes its entire staging directory. Reusing a
// numbered directory for a different basename would also export the old
// file. Leave previous slots intact for VMs still using those shares.
func stageDirectory(state, vmName, base string, index int) (string, int) {
	if !paths.Component(vmName) {
		return "", index
	}
	root, err := os.OpenRoot(state)
	if err != nil {
		return "", index
	}
	defer root.Close()
	parent := filepath.Join("file-mounts", vmName)
	makeDir := func(rel string) bool {
		if err := root.Mkdir(rel, 0700); err != nil && !os.IsExist(err) {
			return false
		}
		info, err := root.Lstat(rel)
		return err == nil && info.IsDir()
	}
	if !makeDir("file-mounts") || !makeDir(parent) {
		return "", index
	}
	for ; ; index++ {
		rel := filepath.Join(parent, strconv.Itoa(index))
		if !makeDir(rel) {
			return "", index
		}
		dir, err := root.Open(rel)
		if err != nil {
			return "", index
		}
		entries, err := dir.ReadDir(2)
		dir.Close()
		if err != nil && err != io.EOF {
			return "", index
		}
		if len(entries) == 0 || len(entries) == 1 && entries[0].Name() == base {
			return paths.Host(filepath.Join(state, rel)), index
		}
	}
}

// Stage puts src at dst by a hardlink, which keeps it in step with the host
// (same inode) without sharing its folder; by a copy when they are on two
// file systems, with a warning: then changes reach the VM on its next start.
func Stage(src, dst string, warn io.Writer) bool {
	// Refreshing an existing VM reads the recorded source again. A file
	// replaced by a symlink must not turn into a share of private state.
	physical, err := paths.Real(src)
	if err != nil {
		return false
	}
	st, err := state.Default()
	if err != nil {
		return false
	}
	home := paths.Home()
	refs := Refs(home, "", string(st), filepath.Join(home, ".lima"))
	if _, bad := UnsafeLocation(physical, refs); bad {
		return false
	}
	if _, bad := CredentialLocation(physical, refs); bad {
		return false
	}
	return stagePhysical(physical, dst, warn)
}

func stagePhysical(src, dst string, warn io.Writer) bool {
	dir := filepath.Dir(dst)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return false
	}
	if info, err := os.Lstat(dir); err != nil || !info.IsDir() {
		return false
	}
	info, err := os.Lstat(src)
	if err != nil || !info.Mode().IsRegular() {
		return false
	}
	if old, err := os.Lstat(dst); err == nil && os.SameFile(info, old) {
		return true
	}
	// Stage beside the destination and publish atomically. A failed refresh
	// must leave the old binding intact, including on a cross-volume copy.
	tmp, err := os.MkdirTemp(dir, ".stage-*")
	if err != nil {
		return false
	}
	defer os.RemoveAll(tmp)
	next := filepath.Join(tmp, "file")
	if os.Link(src, next) == nil {
		linked, err := os.Lstat(next)
		return err == nil && os.SameFile(info, linked) && os.Rename(next, dst) == nil
	}
	in, err := os.Open(src)
	if err != nil {
		return false
	}
	defer in.Close()
	fi, err := in.Stat()
	if err != nil || !os.SameFile(info, fi) {
		return false
	}
	out, err := os.OpenFile(next, os.O_WRONLY|os.O_CREATE|os.O_EXCL, fi.Mode().Perm())
	if err != nil {
		return false
	}
	_, cerr := io.Copy(out, in)
	if err := out.Close(); cerr != nil || err != nil {
		return false
	}
	os.Chtimes(next, fi.ModTime(), fi.ModTime())
	if os.Rename(next, dst) != nil {
		return false
	}
	fmt.Fprintf(warn, "Warning: Staged '%s' via copy (cross-filesystem hardlink failed); live host changes will not propagate until VM (re)start.\n", src)
	return true
}

package mounts

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sylvinus/agent-vm/internal/paths"
)

// What Lima cannot mount, or 0.2 refused: said why.
func TestUnmountable(t *testing.T) {
	for dir, want := range map[string]string{
		"/home/me/proj":     "",
		"/home/me/my proj":  "whitespace",
		"/home/me/a\tb":     "whitespace",
		`/home/me/a"b`:      "a quote",
		`/home/me/a\b`:      "a backslash",
		"/home/me/a\x01b":   "a control character",
		"/home/me/été/proj": "",
		"/home/me/R&D":      "",
		"/{{.Home}}":        "a template",
		"/home/me/a\xffb":   "not valid UTF-8",
		"/home/me/a\u2028b": "whitespace",
	} {
		why, bad := Unmountable(dir)
		if bad != (want != "") || !strings.Contains(why, want) {
			t.Errorf("%q: %q %v", dir, why, bad)
		}
	}
}

// A single file given as a symlink (stow's dotfiles) is staged as the file
// it names, in step with it: not as a link pointing out of the staging
// folder, which the VM could not follow.
func TestStageSymlink(t *testing.T) {
	dir := t.TempDir()
	real := filepath.Join(dir, "dotfiles", "gitconfig")
	os.MkdirAll(filepath.Dir(real), 0o755)
	os.WriteFile(real, []byte("v1"), 0o644)
	link := filepath.Join(dir, ".gitconfig")
	os.Symlink(real, link)
	dst := filepath.Join(dir, "stage", "f")
	if !Stage(link, dst, io.Discard) {
		t.Fatal("not staged")
	}
	if fi, err := os.Lstat(dst); err != nil || fi.Mode()&os.ModeSymlink != 0 {
		t.Fatalf("staged as a link: %v %v", fi, err)
	}
	os.WriteFile(real, []byte("v2"), 0o644)
	if b, _ := os.ReadFile(dst); string(b) != "v2" {
		t.Errorf("not in step with the file: %q", b)
	}
}

// Where the file system ignores case, the home folder in other capitals is
// the home folder.
func TestUnsafeLocationNoCase(t *testing.T) {
	s := newSandbox(t)
	refs := Refs(s.home, filepath.Join(s.root, "self"), s.state, filepath.Join(s.state, "lima"))
	upper := strings.ToUpper(s.home)
	// On a file system that ignores case the uppercased home is the
	// home folder, and refused below; here case matters.
	if !paths.NoCase() {
		if _, bad := UnsafeLocation(upper, refs); bad {
			t.Error("refused where case matters")
		}
	}
	old := paths.NoCase
	paths.NoCase = func() bool { return true }
	t.Cleanup(func() { paths.NoCase = old })
	refs = Refs(s.home, filepath.Join(s.root, "self"), s.state, filepath.Join(s.state, "lima"))
	if why, bad := UnsafeLocation(upper, refs); !bad || !strings.Contains(why, "your home directory") {
		t.Errorf("home in capitals: %q %v", why, bad)
	}
	if why, bad := UnsafeLocation(strings.ToUpper(s.state)+"/x", refs); !bad {
		t.Errorf("inside the state dir in capitals: %q %v", why, bad)
	}
}

// Folders of credentials and applications' data under the home folder are
// refused as projects, from inside, equal or above, through links, with the
// case a case-ignoring file system gives them; the other folders of the home
// folder are not.
func TestCredentialLocation(t *testing.T) {
	s := newSandbox(t)
	for _, d := range []string{".ssh/keys", ".config/gcloud", "Library/Keychains", ".local/share/keyrings", ".local/src", ".sshx", "work/.ssh-notes", ".mozilla",
		"Library/CloudStorage/OneDrive-personal/proj", "Library/CloudStorage/provider",
		"Library/Mobile Documents/com~apple~CloudDocs/proj", "Library/Mobile Documents/iCloud~com~vendor~app/Documents",
		"Library/CloudStorage2/x", "Library/Mobile Documents/com~apple~CloudDocs-old/x"} {
		os.MkdirAll(filepath.Join(s.home, d), 0o755)
	}
	os.MkdirAll(filepath.Join(s.root, "appdata", "app"), 0o755)
	t.Setenv("APPDATA", filepath.Join(s.root, "appdata"))
	t.Setenv("LOCALAPPDATA", "")
	t.Setenv("XDG_CONFIG_HOME", "")
	os.Symlink(s.home+"/.ssh", s.proj+"/lnk")
	refs := s.refs()
	for _, c := range []struct {
		dir string
		bad bool
	}{
		{s.home + "/.ssh", true},
		{s.home + "/.ssh/keys", true},
		{s.home + "/.config", true},
		{s.home + "/.config/gcloud", true},
		{s.home + "/Library/Keychains", true},
		{s.home + "/.mozilla", true},
		{s.home + "/.local", true},
		{s.home + "/.local/share", true},
		{s.home + "/.local/share/keyrings", true},
		{s.proj + "/lnk", true},
		{s.root + "/appdata/app", true},
		// The cloud drives under ~/Library go through; ~/Library itself,
		// its aggregates and its other folders do not.
		{s.home + "/Library/CloudStorage/OneDrive-personal/proj", false},
		{s.home + "/Library/CloudStorage/provider", false},
		{s.home + "/Library/Mobile Documents/com~apple~CloudDocs", false},
		{s.home + "/Library/Mobile Documents/com~apple~CloudDocs/sub", false},
		{s.home + "/Library/CloudStorage", true},
		{s.home + "/Library", true},
		{s.home + "/Library/Mobile Documents", true},
		{s.home + "/Library/Mobile Documents/iCloud~com~vendor~app/Documents", true},
		{s.home + "/Library/CloudStorage2/x", true},
		{s.home + "/Library/Mobile Documents/com~apple~CloudDocs-old/x", true},
		{s.proj, false},
		{s.proj + "/sub", false},
		{s.home + "/.local/src", false},
		{s.home + "/.sshx", false},
		{s.home + "/work/.ssh-notes", false},
		{s.root + "/data/a", false},
	} {
		why, bad := CredentialLocation(c.dir, refs)
		if bad != c.bad {
			t.Errorf("%s: %q %v", c.dir, why, bad)
		}
		if _, bad := UnsafeProject(c.dir, refs); c.bad && !bad {
			t.Errorf("UnsafeProject lets %s through", c.dir)
		}
	}
	if why, _ := CredentialLocation(s.home+"/.ssh", refs); !strings.Contains(why, "~/.ssh") {
		t.Errorf("why: %q", why)
	}
	// A credentials folder that is a link to another: that one counts too.
	os.RemoveAll(s.home + "/.aws")
	os.MkdirAll(s.root+"/dotfiles/aws", 0o755)
	os.Symlink(s.root+"/dotfiles/aws", s.home+"/.aws")
	if _, bad := CredentialLocation(s.root+"/dotfiles/aws", refs); !bad {
		t.Error("the target of ~/.aws was let through")
	}
	// A cloud drive reached through a link counts, as dir is resolved.
	os.Symlink(s.home+"/Library/CloudStorage/OneDrive-personal", s.home+"/OneDrive")
	if _, bad := CredentialLocation(s.home+"/OneDrive/proj", refs); bad {
		t.Error("a link to a cloud drive was refused")
	}
	// A cloud drive's name on a link elsewhere: the Library rule holds.
	os.MkdirAll(s.home+"/Library/Keychains/proj", 0o755)
	os.Symlink(s.home+"/Library/Keychains", s.home+"/CloudStorage")
	if _, bad := CredentialLocation(s.home+"/CloudStorage/proj", refs); !bad {
		t.Error("a link named CloudStorage, to Keychains, was let through")
	}
	// Other capitals, where the file system ignores case.
	old := paths.NoCase
	paths.NoCase = func() bool { return true }
	t.Cleanup(func() { paths.NoCase = old })
	refs = s.refs()
	if _, bad := CredentialLocation(strings.ToUpper(s.home)+"/.SSH", refs); !bad {
		t.Error("~/.SSH let through where case is ignored")
	}
	if _, bad := CredentialLocation(strings.ToUpper(s.home+"/Library/CloudStorage/OneDrive-personal/proj"), refs); bad {
		t.Error("a cloud drive in capitals refused where case is ignored")
	}
	if _, bad := CredentialLocation(strings.ToUpper(s.home+"/Library/Keychains"), refs); !bad {
		t.Error("Keychains in capitals let through where case is ignored")
	}
}

func TestVolumeUsesCheckedTargetAndRefusesCredentials(t *testing.T) {
	s := newSandbox(t)
	t.Chdir(s.home)
	if err := os.Mkdir(filepath.Join(s.home, ".ssh"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(s.home, ".ssh"), "keys"); err != nil {
		t.Skip(err)
	}
	file := filepath.Join(s.state, "volumes")
	if err := os.WriteFile(file, []byte(".agent-vm:/state\nkeys:/keys\n"+s.root+"/alink:/data:rw\n"), 0600); err != nil {
		t.Fatal(err)
	}
	entries := Entries(file, s.proj, s.home, s.refs(), io.Discard)
	if len(entries) != 1 || entries[0].Dst != "/data" {
		t.Fatalf("volumes: %+v", entries)
	}
	if err := os.Rename(s.root+"/alink", s.root+"/previous"); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(s.state, s.root+"/alink"); err != nil {
		t.Fatal(err)
	}
	mounts, _ := Build(Shares{VM: "vm", Dir: s.proj, Writable: true, Entries: entries, StateDir: s.state, Warn: io.Discard})
	if len(mounts) != 2 || mounts[1].Location != s.root+"/data/a" {
		t.Fatalf("unchecked mount: %+v", mounts)
	}
}

func TestFileShareDoesNotExposePreviousFile(t *testing.T) {
	s := newSandbox(t)
	shares := Shares{VM: "vm", Dir: s.proj, StateDir: s.state, Warn: io.Discard}
	for _, name := range []string{"old", "new"} {
		src := filepath.Join(s.root, name)
		if err := os.WriteFile(src, []byte(name), 0600); err != nil {
			t.Fatal(err)
		}
		shares.Entries = []Entry{{Src: src, Dst: "/mnt/file"}}
		ms, files := Build(shares)
		if len(ms) != 2 || len(files) != 1 {
			t.Fatalf("missing file: %+v", files)
		}
		items, err := os.ReadDir(ms[1].Location)
		if err != nil || len(items) != 1 || items[0].Name() != name {
			t.Fatalf("shared extra files: %v, %v", items, err)
		}
		if Stage(src+".missing", files[0].Staging, io.Discard) {
			t.Fatal("staged missing file")
		}
		if b, err := os.ReadFile(files[0].Staging); err != nil || string(b) != name {
			t.Fatal("failed refresh discarded prior copy")
		}
	}
}

func TestFileShareRejectsLinkedStageParent(t *testing.T) {
	s := newSandbox(t)
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(s.state, "file-mounts")); err != nil {
		t.Skip(err)
	}
	_, files := Build(Shares{VM: "vm", Dir: s.proj, StateDir: s.state, Warn: io.Discard, Entries: []Entry{{Src: s.root + "/data/file.txt"}}})
	if len(files) != 0 {
		t.Fatal("used a linked staging directory")
	}
	if entries, err := os.ReadDir(outside); err != nil || len(entries) != 0 {
		t.Fatal("wrote outside state")
	}
}

func TestStageRefreshRejectsMovedSecrets(t *testing.T) {
	s := newSandbox(t)
	t.Setenv("HOME", s.home)
	t.Setenv("USERPROFILE", s.home)
	t.Setenv("AGENT_VM_STATE_DIR", s.state)
	src, dst := s.root+"/data/file.txt", s.root+"/stage/file"
	if !Stage(src, dst, io.Discard) {
		t.Fatal("ordinary file refused")
	}
	if err := os.Rename(src, s.state+"/secret"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(s.state+"/key", []byte("secret"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(s.state+"/key", src); err != nil {
		t.Skip(err)
	}
	if Stage(src, dst, io.Discard) {
		t.Fatal("refreshed a private source")
	}
	if b, err := os.ReadFile(dst); err != nil || string(b) != "x" {
		t.Fatal("lost prior staged bytes", err)
	}
	if err := os.Mkdir(s.state+"/lima", 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("lima", s.state+"/file-mounts"); err != nil {
		t.Fatal(err)
	}
	if dir, _ := stageDirectory(s.state, "vm", "file", 0); dir != "" {
		t.Fatal("staged into another private directory")
	}
}

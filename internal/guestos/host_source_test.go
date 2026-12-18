package guestos

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/sylvinus/agent-vm/internal/hostimage"
)

func TestHostSourcePublishesOneVerifiedMediaReceipt(t *testing.T) {
	profile := t.TempDir()
	source := hostimage.Plan{Host: hostimage.Identity{System: Windows11, Version: "25H2", Build: "26200.9", Edition: "Professional", Language: "zh-CN", Arch: "amd64"}, Version: "25H2", Build: "26200.8", Format: "esd", URL: "http://dl.delivery.mp.microsoft.com/example.esd", Digest: "sha256:" + strings.Repeat("a", 64), Bytes: 10}
	install := Installation{Version: 1, ID: uuid.New(), System: Windows11, EditorTerms: true, Source: source}
	if err := SaveInstallation(profile, install); err != nil {
		t.Fatal(err)
	}
	original, _ := os.ReadFile(filepath.Join(profile, installRecord))
	ready := source
	ready.Path = filepath.Join(profile, "system.esd")
	ready.Modified = 123
	if err := RecordPreparedMedia(profile, install.ID, ready); err != nil {
		t.Fatal(err)
	}
	loaded, err := LoadInstallation(profile)
	if err != nil || loaded.Media != ready.Path || loaded.Source != ready {
		t.Fatalf("loaded: %+v %v", loaded, err)
	}
	if err := SaveInstallation(profile, *loaded); err != nil {
		t.Fatal(err)
	}
	if err := RecordPreparedMedia(profile, install.ID, ready); err != nil {
		t.Fatal(err)
	}
	after, _ := os.ReadFile(filepath.Join(profile, installRecord))
	if string(original) != string(after) {
		t.Fatal("changed original installation choice")
	}
	changed := ready
	changed.Host.Edition = "Enterprise"
	if err := RecordPreparedMedia(profile, install.ID, changed); err == nil {
		t.Fatal("accepted another edition")
	}
	if err := RecordPreparedMedia(profile, uuid.New(), ready); err == nil {
		t.Fatal("accepted another installation")
	}
	changed = ready
	changed.Path = filepath.Join(profile, "other.esd")
	if err := RecordPreparedMedia(profile, install.ID, changed); err == nil {
		t.Fatal("replaced published media")
	}
}

func TestLegacyInstallationOmitsSource(t *testing.T) {
	profile := t.TempDir()
	if err := SaveInstallation(profile, Installation{Version: 1, ID: uuid.New(), System: MacOS}); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(filepath.Join(profile, installRecord))
	if strings.Contains(string(data), `"source"`) {
		t.Fatal("legacy choice acquired source metadata")
	}
}

func TestWindowsCloneCleanupTracksRetainedCredential(t *testing.T) {
	profile := t.TempDir()
	source := hostimage.Plan{
		Host:    hostimage.Identity{System: Windows11, Version: "25H2", Edition: "Professional", Language: "zh-CN", Arch: "amd64"},
		Version: "25H2", Build: "26200.8", Format: "esd", Path: filepath.Join(profile, "system.esd"),
	}
	install := Installation{Version: 1, ID: uuid.New(), System: Windows11, EditorTerms: true, Source: source}
	if err := SaveInstallation(profile, install); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(profile, "windows-setup-"+strings.ReplaceAll(install.ID.String(), "-", "")+".dpapi")
	if err := os.WriteFile(path, []byte("encrypted-fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	pending, err := WindowsCloneCleanupPending(profile)
	if err != nil || !pending {
		t.Fatalf("retained credential bypassed cleanup: %v %v", pending, err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	pending, err = WindowsCloneCleanupPending(profile)
	if err != nil || pending {
		t.Fatalf("completed cleanup still blocks activation: %v %v", pending, err)
	}
}

func TestLinuxCloneKeepsItsChoiceAfterBaseInstallation(t *testing.T) {
	for _, name := range []string{"base-building", "base"} {
		t.Run(name, func(t *testing.T) {
			profile := t.TempDir()
			install := Installation{
				Version: 1, ID: uuid.New(), System: "ubuntu-22.04",
				Source: hostimage.Plan{
					Host:    hostimage.Identity{System: "ubuntu-22.04", Version: "22.04", Arch: "amd64"},
					Version: "22.04", Format: "qcow2", Path: filepath.Join(profile, "ubuntu.img"),
					Digest: "sha256:" + strings.Repeat("a", 64),
				},
			}
			if err := SaveInstallation(profile, install); err != nil {
				t.Fatal(err)
			}
			disk := filepath.Join(profile, "state", "lima", name)
			if err := os.MkdirAll(disk, 0700); err != nil {
				t.Fatal(err)
			}
			unstarted, err := UnstartedInstallation(profile, install)
			if err != nil || unstarted {
				t.Fatalf("existing base was treated as an unstarted choice: %v %v", unstarted, err)
			}
			if err := ClearUnstartedInstallation(profile, install.ID); err == nil {
				t.Fatal("cleared a choice that already produced a base disk")
			}
			if err := FinishLinuxInstallation(profile, install.ID); err == nil {
				t.Fatal("finished without a durable Linux choice")
			}
			if pending, err := LoadInstallation(profile); err != nil || pending == nil {
				t.Fatal("lost installation recovery information", err)
			}
			if err := hostimage.WriteLinuxTemplate(filepath.Join(profile, "state"), install.Source); err != nil {
				t.Fatal(err)
			}
			if err := FinishLinuxInstallation(profile, install.ID); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(disk); err != nil {
				t.Fatal("finishing the installation affected its disk", err)
			}
		})
	}
}

func TestFinishLinuxRequiresOriginalDebianImage(t *testing.T) {
	profile := t.TempDir()
	p := hostimage.Plan{Host: hostimage.Identity{System: "debian-13", Arch: "amd64", Version: "13"}, Version: "13", Format: "qcow2", Path: filepath.Join(profile, "image"), Digest: "sha256:" + strings.Repeat("a", 64)}
	i := Installation{ID: uuid.New(), Version: 1, System: p.Host.System, Source: p}
	if err := SaveInstallation(profile, i); err != nil {
		t.Fatal(err)
	}
	if err := FinishLinuxInstallation(profile, i.ID); err == nil {
		t.Fatal("implicit Debian template discarded recovery information")
	}
	p.Digest = "sha256:" + strings.Repeat("b", 64)
	if err := hostimage.WriteLinuxTemplate(filepath.Join(profile, "state"), p); err != nil {
		t.Fatal(err)
	}
	if err := FinishLinuxInstallation(profile, i.ID); err == nil {
		t.Fatal("finished with a different Debian image")
	}
	if pending, err := LoadInstallation(profile); err != nil || pending == nil || *pending != i {
		t.Fatal("lost original selection", err)
	}
}

func TestReceiptBindsAppleManifest(t *testing.T) {
	chosen := hostimage.Plan{Host: hostimage.Identity{System: MacOS, Arch: "amd64", Version: "15.8.2", Build: "24H232"}, Version: "15.8.3", Build: "24H241", Format: "pkgdmg", URL: "https://swcdn.apple.com/InstallAssistant.pkg", Bytes: 123, IntegrityURL: "https://swcdn.apple.com/manifest", IntegritySHA256: strings.Repeat("a", 64)}
	ready := chosen
	ready.Path = filepath.Join(t.TempDir(), "media.pkg")
	ready.Digest = "sha256:" + strings.Repeat("b", 64)
	if err := matchPreparedMedia(chosen, ready); err != nil {
		t.Fatal(err)
	}
	ready.IntegritySHA256 = strings.Repeat("c", 64)
	if err := matchPreparedMedia(chosen, ready); err == nil {
		t.Fatal("accepted another integrity manifest")
	}
	if err := VerifyMediaDigest(t.Context(), os.DevNull, "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"); err == nil {
		t.Fatal("accepted a device as media")
	}
}

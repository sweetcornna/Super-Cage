package cage

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/sylvinus/agent-vm/internal/guestprofile"
	"github.com/sylvinus/agent-vm/internal/paths"
)

type runningProfile struct {
	PID         int    `json:"pid"`
	Started     string `json:"started,omitempty"`
	Fingerprint string `json:"fingerprint"`
	JobID       string `json:"job_id,omitempty"`
}

// ProcessStartMatches reports false when pid now belongs to a process started
// at a different time than the record. After a reboot or crash the recorded
// PID can be reused by an unrelated process. Records from older versions carry
// no start time and keep the previous PID-only behavior. Where the platform
// exposes start times, Cage can always read those of its own processes; an
// unreadable one belongs to another account or a protected system process,
// such as a Windows service that took over the PID after a reboot.
func ProcessStartMatches(pid int, started string) bool {
	if started == "" {
		return true
	}
	current := processStartToken(pid)
	if current == "" {
		return processStartToken(os.Getpid()) == ""
	}
	return current == started
}

func (r runningProfile) alive() bool {
	return r.PID > 0 && profileProcessAlive(r.PID) && ProcessStartMatches(r.PID, r.Started)
}

func (c Config) Fingerprint() string {
	c.ExitPolicy = c.ExitPolicy.Normalized()
	// GuestProfile lives in a separate file, but the safety report and the
	// running instance must bind the same guest identity as the network.
	b, _ := json.Marshal(struct {
		Config
		Guest *guestprofile.Profile `json:"guest_profile,omitempty"`
	}{c, c.GuestProfile})
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

func (c Config) RecordRunning(state, name string) error {
	if !paths.Component(name) {
		return errors.New("invalid cage instance name")
	}
	dir := filepath.Join(state, "lima", name)
	return c.RecordRunningAt(dir)
}

// RecordRunningAt records the network owner's identity in the runtime's real
// instance directory; container environments do not create Lima metadata.
func (c Config) RecordRunningAt(dir string) error {
	pid := os.Getpid()
	b, _ := json.Marshal(runningProfile{PID: pid, Started: processStartToken(pid), Fingerprint: c.Fingerprint(), JobID: os.Getenv(JobEnv)})
	f, err := os.CreateTemp(dir, ".running-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(b); err != nil {
		f.Close()
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), filepath.Join(dir, "cage-running.json"))
}

// CheckRunning prevents a profile edit from silently leaving a running VM on
// its previous proxy or locale. Stopping and listing remain possible.
func (c Config) CheckRunning(state string) error {
	fingerprint := c.Fingerprint()
	for _, runtime := range []string{"lima", "container"} {
		root := filepath.Join(state, runtime)
		entries, err := os.ReadDir(root)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		for _, entry := range entries {
			if !entry.IsDir() && entry.Type()&os.ModeSymlink == 0 {
				continue
			}
			b, err := os.ReadFile(filepath.Join(root, entry.Name(), "cage-running.json"))
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			if err != nil {
				return err
			}
			var r runningProfile
			if json.Unmarshal(b, &r) != nil {
				return errors.New("invalid running cage profile record")
			}
			if r.alive() && r.Fingerprint != fingerprint {
				return fmt.Errorf("cage configuration changed while a VM is running; run cage stop before restarting")
			}
		}
	}
	return nil
}

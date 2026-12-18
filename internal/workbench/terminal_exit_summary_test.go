package workbench

import (
	"encoding/json"
	"io"
	"strings"
	"testing"
)

// idlePTY is a terminal that never produces output; only its summary is read.
type idlePTY struct{}

func (idlePTY) Read([]byte) (int, error)       { return 0, io.EOF }
func (idlePTY) Write(p []byte) (int, error)    { return len(p), nil }
func (idlePTY) Close() error                   { return nil }
func (idlePTY) Resize(cols, rows uint16) error { return nil }
func (idlePTY) Wait() error                    { return nil }
func (idlePTY) Kill() error                    { return nil }

// The terminal list the workbench reads says how a session ended, so a Codex
// launch the guest refused (75) does not look like an ordinary close.
func TestTerminalSummaryCarriesTheExitCodeOfAnEndedSession(t *testing.T) {
	session := newTerminalSession(idlePTY{})
	session.id, session.kind = "t1", "codex"
	if _, ok := session.summary()["exit_code"]; ok {
		t.Fatalf("a running session has an exit code: %+v", session.summary())
	}
	session.mu.Lock()
	session.exitCode, session.ended = 75, true
	session.mu.Unlock()
	close(session.done)
	summary := session.summary()
	if summary["closed"] != true || summary["exit_code"] != 75 {
		t.Fatalf("ended session: %+v", summary)
	}
	data, err := json.Marshal(summary)
	if err != nil {
		t.Fatal(err)
	}
	var wire struct {
		Closed   bool `json:"closed"`
		ExitCode *int `json:"exit_code"`
	}
	if err := json.Unmarshal(data, &wire); err != nil || !wire.Closed || wire.ExitCode == nil || *wire.ExitCode != 75 {
		t.Fatalf("wire form %s: %v", data, err)
	}
	// A signal or an unknown status says nothing.
	killed := newTerminalSession(idlePTY{})
	close(killed.done)
	if _, ok := killed.summary()["exit_code"]; ok {
		t.Fatalf("an unknown status was reported: %+v", killed.summary())
	}
}

type outputPTY struct {
	idlePTY
	reader *strings.Reader
}

func (p outputPTY) Read(data []byte) (int, error) { return p.reader.Read(data) }

func BenchmarkTerminalRead(b *testing.B) {
	data := strings.Repeat("hello\r\n", 64000)
	reader := strings.NewReader(data)
	session := newTerminalSession(outputPTY{reader: reader})
	session.history = make([]byte, 0, terminalHistoryLimit)
	b.SetBytes(int64(len(data)))
	b.ReportAllocs()
	for b.Loop() {
		reader.Reset(data)
		session.history = session.history[:0]
		session.read()
	}
}

func TestTerminalRateScanSkipsWindowsTitle(t *testing.T) {
	var session terminalSession
	session.appendRateScanBytes([]byte("\x1b]0;C:\\quota exceeded\\project\x1b"))
	session.appendRateScanBytes([]byte("\\prompt"))
	if string(session.rateScanBuf) != "prompt" {
		t.Fatalf("window title leaked into quota scan: %q", session.rateScanBuf)
	}
}

func TestTerminalRemovalKeepsReattachedViewer(t *testing.T) {
	old, next := newTerminalSession(nil), newTerminalSession(nil)
	manager := terminalManager{sessions: map[string]*terminalSession{"id": old}}
	done := make(chan struct{})
	go func() {
		manager.remove("id")
		close(done)
	}()
	<-old.stopping
	manager.mu.Lock()
	manager.sessions["id"] = next
	manager.imported = map[string]bool{"id": true}
	manager.mu.Unlock()
	close(old.done)
	<-done
	if manager.get("id") != next || !manager.imported["id"] {
		t.Fatal("old close removed the new viewer")
	}
}

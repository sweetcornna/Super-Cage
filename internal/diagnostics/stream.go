package diagnostics

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"
	"sync"
	"time"
)

// Stream frames arbitrary stdout/stderr writes before redacting. It never
// writes a partial overlong line, so split credentials cannot leak at a bound.
type Stream struct {
	mu                   sync.Mutex
	store                *Store
	source, level        string
	sink                 func(string)
	consume              func(string) bool
	line                 []byte
	dropping, privateKey bool
	last                 string
	lastLevel            string
	repeated             uint64
	reported             time.Time
	batch                []Event
	batchBytes           int
	err                  error
}

func (s *Store) Stream(source, level string) *Stream {
	return &Stream{store: s, source: source, level: level}
}
func NewStream(store *Store, source, level string, sink func(string)) *Stream {
	return &Stream{store: store, source: source, level: level, sink: sink}
}

// NewStreamWithConsumer lets an internal parser consume complete, bounded lines
// before redaction. The consumer must not publish raw text. A true return hides
// the line from sink; diagnostic storage always receives the redacted message.
func NewStreamWithConsumer(store *Store, source, level string, sink func(string), consume func(string) bool) *Stream {
	s := NewStream(store, source, level, sink)
	s.consume = consume
	return s
}

// flush writes at most 64 KiB of redacted messages; no background queue can
// grow while a slow disk is being drained.
func (s *Stream) flush() {
	if s.store != nil {
		if err := s.store.appendEvents(s.batch); s.err == nil {
			s.err = err
		}
	}
	s.batch = nil
	s.batchBytes = 0
}
func (s *Stream) record(level, message string) {
	consumed := s.consume != nil && s.consume(message)
	message = Redact(message)
	if s.batchBytes+len(message) > 64<<10 {
		s.flush()
	}
	if s.sink != nil && !consumed {
		s.sink(message + "\n")
	}
	s.batch = append(s.batch, Event{Level: level, Source: Redact(s.source), Message: message})
	s.batchBytes += len(message)
	if s.batchBytes >= 64<<10 || len(s.batch) >= 128 {
		s.flush()
	}
}
func (s *Stream) summary() {
	if s.repeated > 0 {
		s.record(s.lastLevel, fmt.Sprintf("[previous output repeated %d additional times]", s.repeated))
		s.repeated = 0
	}
}
func (s *Stream) output(level, line string) {
	// Compare complete raw lines, so distinct credentials never become identical
	// just because redaction removes their values. Never coalesce progress records.
	if line == s.last && !strings.HasPrefix(line, "CAGE_") {
		s.repeated++
		if time.Since(s.reported) >= time.Second {
			s.summary()
			s.reported = time.Now()
		}
		return
	}
	s.summary()
	if level == "" {
		level = s.outputLevel(line)
	}
	s.last = line
	s.lastLevel = level
	s.reported = time.Now()
	s.record(level, line)
}

const beginMarker = "-----BEGIN "

// Even discarded lines may start a private key spanning subsequent lines.
func (s *Stream) keyMaterial() bool {
	begin := bytes.LastIndex(s.line, []byte(beginMarker))
	if begin < 0 && !s.privateKey {
		return false
	}
	end := bytes.LastIndex(s.line, []byte("-----END "))
	if begin >= 0 || end >= 0 {
		s.privateKey = begin > end
	}
	return true
}

func (s *Stream) emit() {
	if !s.keyMaterial() && !s.dropping && len(s.line) > 0 {
		s.output("", string(s.line))
	}
	if s.dropping {
		s.output("warn", "[oversized output line omitted]")
	}
	s.line = s.line[:0]
	s.dropping = false
}

var logfmtLevel = regexp.MustCompile(`^time=(?:"[^"]*"|\S+)\s+level=(\w+)(?:\s|$)`)

// These managed producers provide their own severity; stderr is not an error
// classification. Other streams keep the severity chosen by their caller.
func (s *Stream) outputLevel(line string) string {
	switch s.source {
	case "vm-hostagent", "proxy", "proxy-validation":
	default:
		return s.level
	}
	var entry struct {
		Level string `json:"level"`
	}
	if strings.HasPrefix(strings.TrimSpace(line), "{") {
		_ = json.Unmarshal([]byte(line), &entry)
	}
	if entry.Level == "" {
		if match := logfmtLevel.FindStringSubmatch(line); len(match) == 2 {
			entry.Level = match[1]
		}
	}
	switch entry.Level {
	case "trace", "debug":
		return "debug"
	case "info":
		return "info"
	case "warn", "warning":
		return "warn"
	case "error", "fatal", "panic":
		return "error"
	default:
		return s.level
	}
}
func (s *Stream) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, b := range p {
		if b == '\n' || b == '\r' {
			s.emit()
			continue
		}
		if len(s.line) >= MaxMessage {
			s.keyMaterial()
			// Keep the overlap for a marker crossing this chunk boundary.
			overlap := len(beginMarker) - 1
			copy(s.line, s.line[len(s.line)-overlap:])
			s.line = s.line[:overlap]
			s.dropping = true
		}
		s.line = append(s.line, b)
	}
	s.flush()
	return len(p), nil
}
func (s *Stream) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.emit()
	s.summary()
	s.flush()
	s.line = nil
	s.last = ""
	return s.err
}
func (s *Store) Capture(source, level string, r io.Reader) error {
	w := s.Stream(source, level)
	_, err := io.Copy(w, r)
	return errors.Join(err, w.Close())
}

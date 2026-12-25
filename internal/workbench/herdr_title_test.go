package workbench

import (
	"testing"
	"time"
)

func TestHerdrPendingTitle(t *testing.T) {
	s := &Server{profile: t.TempDir()}
	id := "0123456789abcdef"
	name := herdrTerminalName(id)
	s.rememberHerdrTerminal(id, herdrRecord{Name: name, Title: "Claude 1", Created: time.Now().Unix()})
	s.reconcileHerdrRecordsLocked(herdrList{Running: true})
	for _, title := range []string{"任务甲", "任务乙"} {
		list := cleanHerdrList(herdrList{Running: true, Terminals: []herdrEntry{{Address: "t1", Name: name, Title: title}}})
		s.reconcileHerdrRecordsLocked(list)
		views := s.herdrViews(list)
		if len(views) != 1 || views[0].ID != id || views[0].Title != title || views[0].Imported {
			t.Fatal(views)
		}
	}
}

func TestHerdrPendingExpires(t *testing.T) {
	s := &Server{profile: t.TempDir()}
	id := "0123456789abcdef"
	s.rememberHerdrTerminal(id, herdrRecord{Name: herdrTerminalName(id), Created: time.Now().Add(-2 * time.Minute).Unix()})
	s.reconcileHerdrRecordsLocked(herdrList{Running: true})
	if _, ok := s.herdrRecord(id); ok {
		t.Fatal("未启动的终端记录应当过期")
	}
}

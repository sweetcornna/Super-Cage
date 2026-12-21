package main

import (
	"encoding/json"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
)

func TestOrcaListenerOwnership(t *testing.T) {
	if os.Getenv("CAGE_TEST_ORCA_GROUP") == "" {
		cmd := exec.Command(os.Args[0], "-test.run=^TestOrcaListenerOwnership$")
		cmd.Env = append(os.Environ(), "CAGE_TEST_ORCA_GROUP=1")
		cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		return
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	dir := filepath.Join(home, ".local/share/cage/orca")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp4", orcaBackend+":0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	target := orcaTarget{PID: os.Getpid(), Port: ln.Addr().(*net.TCPAddr).Port, BindMode: "tailscale", Backend: orcaBackend, BindIP: "100.64.0.8"}
	target.BootID, target.ProcIno = orcaProcess(target.PID)
	check := func(record orcaTarget, want bool) {
		t.Helper()
		data, err := json.Marshal(record)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "runtime.json"), data, 0600); err != nil {
			t.Fatal(err)
		}
		if _, ok := managedOrca(target.BindIP); ok != want {
			t.Fatalf("record=%+v got %t", record, ok)
		}
	}
	check(target, true)
	other := target
	other.PID = os.Getppid()
	other.BootID, other.ProcIno = orcaProcess(other.PID)
	check(other, false)
	other = target
	other.ProcIno++
	check(other, false)
	other = target
	other.BootID = ""
	check(other, false)
	other = target
	other.BindMode = "loopback"
	check(other, false)
	other = target
	other.Backend = "127.0.0.1"
	check(other, false)
	ln.Close()
	check(target, false)

	// 使用同一程序的直接子进程监听，并验证脱离托管进程组后会被拒绝。
	for _, separate := range []bool{false, true} {
		cmd := exec.Command(os.Args[0], "-test.run=^TestOrcaChildListener$")
		cmd.Env = append(os.Environ(), "CAGE_TEST_ORCA_CHILD=1")
		cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: separate}
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%v: %s", err, out)
		}
	}
}

func TestOrcaChildListener(t *testing.T) {
	if os.Getenv("CAGE_TEST_ORCA_CHILD") != "1" {
		t.Skip("由 TestOrcaListenerOwnership 启动")
	}
	ln, err := net.Listen("tcp4", orcaBackend+":0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	file, err := ln.(*net.TCPListener).File()
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	link, err := os.Readlink(fmt.Sprintf("/proc/self/fd/%d", file.Fd()))
	if err != nil {
		t.Fatal(err)
	}
	if ownsOrcaSocket(os.Getppid(), link) != (syscall.Getpgrp() == os.Getppid()) {
		t.Fatal("Orca 子进程的监听套接字归属与进程组不符")
	}
}

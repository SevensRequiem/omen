//go:build linux

package daemon

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// A closing terminal signals its session, which the browser must not be in.
func TestXdgOpenLeavesTheSession(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(dir, "stat")
	stub := "#!/bin/sh\ncat /proc/$$/stat > \"$1.tmp\" && mv \"$1.tmp\" \"$1\"\n"
	if err := os.WriteFile(filepath.Join(dir, "xdg-open"), []byte(stub), 0o700); err != nil { // #nosec G306 -- a program
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	if _, err := run(t.Context(), "xdg-open", out); err != nil {
		t.Fatal(err)
	}
	var stat []byte
	for range 200 {
		var err error
		if stat, err = os.ReadFile(out); err == nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	// pid (comm) state ppid pgrp session
	pid, _, _ := strings.Cut(string(stat), " ")
	_, rest, _ := strings.Cut(string(stat), ") ")
	if f := strings.Fields(rest); len(f) < 4 || f[3] != pid {
		t.Fatalf("not a session leader (this test's process group is %d): %s", syscall.Getpgrp(), stat)
	}
}

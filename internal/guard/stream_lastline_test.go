// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package guard

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"colonyhall/internal/platform/textutil"
)

// The last line (the client's result event) must never be lost when the
// process exits right after writing it, even after a large output.
func TestExecStreamRunnerKeepsLastLine(t *testing.T) {
	name := "sh"
	args := []string{"-c", `echo first; sleep 0.1; echo '{"type":"result"}'`}
	if runtime.GOOS == "windows" {
		script := filepath.Join(t.TempDir(), "emit.cmd")
		body := "@echo off\r\necho first\r\nping -n 2 127.0.0.1 >nul\r\necho {\"type\":\"result\"}\r\n"
		if err := os.WriteFile(script, []byte(body), 0o700); err != nil {
			t.Fatal(err)
		}
		name = "cmd.exe"
		args = []string{"/C", script}
	}
	for i := 0; i < 5; i++ {
		var last string
		slow := 0
		err := ExecStreamRunner(context.Background(), "", name, args, nil, func(line string) {
			if slow == 0 {
				slow++
				time.Sleep(300 * time.Millisecond) // a slow consumer, like a step callback doing I/O
			}
			last = strings.TrimRight(line, "\r")
		})
		if err != nil {
			t.Fatalf("run %d: %v", i, err)
		}
		if last != `{"type":"result"}` {
			t.Fatalf("run %d: last line lost, got %q", i, textutil.Fit(last, 40))
		}
	}
}

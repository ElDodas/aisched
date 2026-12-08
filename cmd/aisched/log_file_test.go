package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRotatingLog(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "test.log")
	log := &rotatingLog{path: path, limit: 8}
	for _, step := range []struct {
		write  string
		active string
		backup string
	}{
		{"first", "first", ""},
		{"...", "first...", ""},
		{"second", "second", "first..."},
		{"third", "third", "second"},
		{"123456789", "9", "12345678"},
	} {
		n, err := log.Write([]byte(step.write))
		if err != nil || n != len(step.write) {
			t.Fatalf("write %q: n = %d, err = %v", step.write, n, err)
		}
		if got, err := os.ReadFile(path); err != nil || string(got) != step.active {
			t.Fatalf("active log = %q, err = %v, want %q", got, err, step.active)
		}
		files, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		if step.backup == "" {
			if len(files) != 1 {
				t.Fatalf("before rotation: got %d files, want 1", len(files))
			}
			continue
		}
		if got, err := os.ReadFile(path + ".1"); err != nil || string(got) != step.backup {
			t.Fatalf("backup log = %q, err = %v, want %q", got, err, step.backup)
		}
		if len(files) != 2 {
			t.Fatalf("after rotation: got %d files, want 2", len(files))
		}
	}
}

func TestGlobalLogFileCapturesOutputAndErrors(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.log")
	var terminal bytes.Buffer
	for _, tc := range []struct {
		args    []string
		wantErr bool
	}{
		{[]string{"--log-file", path, "serve", "--help"}, false},
		{[]string{"serve", "--log-file", path, "--addr", "0.0.0.0:8742"}, true},
	} {
		cmd := newCommand(time.Now)
		cmd.SetOut(&terminal)
		cmd.SetErr(&terminal)
		cmd.SetArgs(tc.args)
		if err := runCommand(cmd); (err != nil) != tc.wantErr {
			t.Fatalf("%v: err = %v, want error %t", tc.args, err, tc.wantErr)
		}
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(got), "aisched serve") || !strings.Contains(string(got), `refusing to listen on "0.0.0.0"`) {
		t.Fatalf("missing help or command error in log: %s", got)
	}
	if terminal.Len() != 0 {
		t.Fatalf("unexpected terminal output: %q", terminal.String())
	}
}

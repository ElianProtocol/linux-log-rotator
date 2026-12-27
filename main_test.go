package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

var testTime = time.Date(2026, 1, 2, 3, 4, 5, 6, time.UTC)

func writeLog(t *testing.T, path, text string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
}

func expectContents(t *testing.T, path, want string) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil || string(data) != want {
		t.Fatalf("%s = %q, err=%v; want %q", path, data, err, want)
	}
}

func expectPrivate(t *testing.T, path string) {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm()&0077 != 0 {
		t.Fatalf("permissions too broad: %o", info.Mode().Perm())
	}
}

func TestRotateRepeatedAndCollision(t *testing.T) {
	path := filepath.Join(t.TempDir(), "pinger_sync.log")
	writeLog(t, path, "first\n")
	stem := path + "." + testTime.UTC().Format("20060102T150405.000000000Z")
	collision := stem + ".bak"
	writeLog(t, collision, "must survive")
	first, err := rotate(path, testTime)
	if err != nil {
		t.Fatal(err)
	}
	expectContents(t, collision, "must survive")
	expectContents(t, first, "first\n")
	expectContents(t, path, "")
	expectPrivate(t, first)
	expectPrivate(t, path)
	writeLog(t, path, "second\n")
	second, err := rotate(path, testTime)
	if err != nil {
		t.Fatal(err)
	}
	if second == first || second == collision {
		t.Fatal("reused archive name")
	}
	expectContents(t, collision, "must survive")
	expectContents(t, first, "first\n")
	expectContents(t, second, "second\n")
	expectContents(t, path, "")
}

func TestMissingAndSymlink(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "missing")
	if _, err := rotate(path, testTime); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing source: %v", err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("created missing source")
	}
	target := filepath.Join(dir, "actual")
	writeLog(t, target, "safe")
	if err := os.Symlink(target, path); err != nil {
		t.Fatal(err)
	}
	if _, err := rotate(path, testTime); err == nil {
		t.Fatal("accepted symlink")
	}
	expectContents(t, target, "safe")
	if info, err := os.Lstat(path); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatal("changed symlink")
	}
}

func TestFailedCreationAndReplacement(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.log")
	writeLog(t, path, "original")
	denied := errors.New("injected failure")
	archive, err := rotateWith(path, testTime, func(string, string) (*os.File, error) { return nil, denied }, os.Rename)
	if !errors.Is(err, denied) || archive != "" {
		t.Fatalf("create failure: %q, %v", archive, err)
	}
	expectContents(t, path, "original")
	archive, err = rotateWith(path, testTime, os.CreateTemp, func(string, string) error { return denied })
	if !errors.Is(err, denied) || archive == "" {
		t.Fatalf("replace failure: %q, %v", archive, err)
	}
	expectContents(t, archive, "original")
	expectContents(t, path, "original")
}

func TestExistingLockAndCLIError(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.log")
	writeLog(t, path, "original")
	writeLog(t, path+".rotate.lock", "other invocation")
	if _, err := rotate(path, testTime); !errors.Is(err, os.ErrExist) {
		t.Fatalf("lock error: %v", err)
	}
	expectContents(t, path, "original")
	expectContents(t, path+".rotate.lock", "other invocation")
	var out, stderr bytes.Buffer
	if code := run([]string{"-log", path}, &out, &stderr); code != 1 || out.Len() != 0 || stderr.Len() == 0 {
		t.Fatalf("unexpected CLI result: %d %q %q", code, out.String(), stderr.String())
	}
	if code := run([]string{"-unknown"}, &out, &stderr); code != 2 {
		t.Fatalf("invalid CLI flag exit: %d", code)
	}
}

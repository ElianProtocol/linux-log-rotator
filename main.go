package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"
)

const defaultLog = "pinger_sync.log"

// rotate is intended only for a stopped producer in a trusted directory.
func rotate(path string, now time.Time) (string, error) {
	return rotateWith(path, now, os.CreateTemp, os.Rename)
}

func rotateWith(path string, now time.Time, createTemp func(string, string) (*os.File, error), replace func(string, string) error) (string, error) {
	path, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	dir, base := filepath.Dir(path), filepath.Base(path)
	// Serialize invocations of this utility. Never remove someone else's lock.
	lockPath := path + ".rotate.lock"
	lock, err := os.OpenFile(lockPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return "", fmt.Errorf("acquire rotation lock: %w", err)
	}
	defer os.Remove(lockPath)
	if err := lock.Close(); err != nil {
		return "", fmt.Errorf("close rotation lock: %w", err)
	}
	info, err := os.Lstat(path)
	if err != nil {
		return "", fmt.Errorf("inspect source: %w", err)
	}
	if !info.Mode().IsRegular() {
		return "", errors.New("source must be a regular file, not a symlink")
	}
	source, err := os.Open(path)
	if err != nil {
		return "", fmt.Errorf("open source: %w", err)
	}
	defer source.Close()
	opened, err := source.Stat()
	if err != nil {
		return "", err
	}
	if !os.SameFile(info, opened) {
		return "", errors.New("source changed while opening")
	}

	// Prepare and sync the replacement before changing the source.
	empty, err := createTemp(dir, "."+base+".new-*")
	if err != nil {
		return "", fmt.Errorf("create replacement: %w", err)
	}
	emptyPath := empty.Name()
	defer os.Remove(emptyPath)
	syncErr := empty.Sync()
	closeErr := empty.Close()
	if syncErr != nil {
		return "", fmt.Errorf("sync replacement: %w", syncErr)
	}
	if closeErr != nil {
		return "", fmt.Errorf("close replacement: %w", closeErr)
	}

	// Reserve an archive name exclusively; collisions never overwrite a file.
	stem := path + "." + now.UTC().Format("20060102T150405.000000000Z")
	var archive *os.File
	var archivePath string
	for i := 0; i < 1000; i++ {
		archivePath = stem + ".bak"
		if i > 0 {
			archivePath = fmt.Sprintf("%s-%d.bak", stem, i)
		}
		archive, err = os.OpenFile(archivePath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if !errors.Is(err, os.ErrExist) {
			break
		}
	}
	if err != nil {
		return "", fmt.Errorf("create archive: %w", err)
	}
	// A partial archive is never treated as successful. The old source stays intact.
	n, copyErr := io.Copy(archive, source)
	syncErr = archive.Sync()
	closeErr = archive.Close()
	if copyErr != nil || syncErr != nil || closeErr != nil || n != opened.Size() {
		_ = os.Remove(archivePath)
		if copyErr != nil {
			return "", fmt.Errorf("copy archive: %w", copyErr)
		}
		if syncErr != nil {
			return "", fmt.Errorf("sync archive: %w", syncErr)
		}
		if closeErr != nil {
			return "", fmt.Errorf("close archive: %w", closeErr)
		}
		return "", errors.New("source size changed during copying; stop the producer")
	}
	// Persist the archive directory entry before replacing the original.
	if err := syncDirectory(dir); err != nil {
		return archivePath, fmt.Errorf("sync archive directory (original retained): %w", err)
	}
	current, err := os.Lstat(path)
	if err != nil || !os.SameFile(info, current) || current.Size() != opened.Size() || !current.ModTime().Equal(opened.ModTime()) {
		return archivePath, errors.New("source changed; stopped before replacement; archive retained")
	}
	if err := replace(emptyPath, path); err != nil {
		return archivePath, fmt.Errorf("replace original (original and archive retained): %w", err)
	}
	if err := syncDirectory(dir); err != nil {
		return archivePath, fmt.Errorf("replacement done, but directory sync not confirmed: %w", err)
	}
	return archivePath, nil
}

func syncDirectory(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return f.Sync()
}

func run(args []string, out, stderr io.Writer) int {
	flags := flag.NewFlagSet("linux-log-rotator", flag.ContinueOnError)
	flags.SetOutput(stderr)
	path := flags.String("log", defaultLog, "path to a stopped producer's regular log file")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if flags.NArg() != 0 || *path == "" {
		fmt.Fprintln(stderr, "expected -log PATH (no positional arguments)")
		return 2
	}
	archive, err := rotate(*path, time.Now())
	if err != nil {
		fmt.Fprintln(stderr, "rotation failed:", err)
		if archive != "" {
			fmt.Fprintln(stderr, "archive retained:", archive)
		}
		return 1
	}
	fmt.Fprintln(out, "Archive:", archive)
	fmt.Fprintln(out, "New empty log:", *path)
	return 0
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

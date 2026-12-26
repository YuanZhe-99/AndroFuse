package atomicfile

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// TestOverlappingWrites publishes a second write while the first still owns its staging file.
func TestOverlappingWrites(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "state")
	if err := os.WriteFile(path+".tmp", []byte("other"), 0o600); err != nil {
		t.Fatal(err)
	}
	err := replace(path, func(f *os.File) error {
		if _, err := f.WriteString("partial"); err != nil {
			return err
		}
		if err := WriteFile(path, []byte("complete")); err != nil {
			return err
		}
		return io.ErrShortWrite
	})
	if !errors.Is(err, io.ErrShortWrite) {
		t.Fatalf("expected write failure, got %v", err)
	}
	for name, want := range map[string]string{path: "complete", path + ".tmp": "other"} {
		if data, err := os.ReadFile(name); err != nil || string(data) != want {
			t.Fatalf("%s: got %q, %v, want %q", name, data, err, want)
		}
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 2 {
		t.Fatalf("unexpected files after failed write: %v, %v", entries, err)
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm()&^0o600 != 0 {
			t.Fatalf("unexpected permissions: %v", info.Mode())
		}
	}
}

// TestCloseFailure forces the final close to fail before replacing an existing file.
func TestCloseFailure(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "state")
	if err := WriteFile(path, []byte("original")); err != nil {
		t.Fatal(err)
	}
	err := replace(path, func(f *os.File) error { return f.Close() })
	if !errors.Is(err, os.ErrClosed) {
		t.Fatalf("expected close failure, got %v", err)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "original" {
		t.Fatalf("destination changed: %q, %v", data, err)
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 1 {
		t.Fatalf("unexpected files after failed close: %v, %v", entries, err)
	}
}

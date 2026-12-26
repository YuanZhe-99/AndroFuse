package main

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"testing/fstest"
)

// TestDownloadRenameFailure exercises a verified payload without network access.
func TestDownloadRenameFailure(t *testing.T) {
	data := []byte("fixture")
	previous := http.DefaultTransport
	http.DefaultTransport = http.NewFileTransportFS(fstest.MapFS{"payload": {Data: data}})
	t.Cleanup(func() { http.DefaultTransport = previous })
	dir := t.TempDir()
	dst := filepath.Join(dir, "archive")
	if err := os.Mkdir(dst, 0o700); err != nil {
		t.Fatal(err)
	}
	err := downloadAndVerify("file:///payload", dst, fmt.Sprintf("%x", sha256.Sum256(data)))
	var renameErr *os.LinkError
	if !errors.As(err, &renameErr) || renameErr.New != dst {
		t.Fatalf("expected rename failure, got %v", err)
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 1 || !entries[0].IsDir() {
		t.Fatalf("unexpected files after failed rename: %v, %v", entries, err)
	}
}

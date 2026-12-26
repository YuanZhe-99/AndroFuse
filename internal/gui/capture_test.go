package gui

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

// TestCaptureRenameFailure keeps another writer's staging file intact.
func TestCaptureRenameFailure(t *testing.T) {
	dir := t.TempDir()
	dst := filepath.Join(dir, "frame.png")
	if err := os.Mkdir(dst, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dst+".tmp", []byte("other"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := SaveNV12AsPNG(dst, 2, 2, 2, 2, make([]byte, 4), make([]byte, 2)); err == nil {
		t.Fatal("replaced a directory with a screenshot")
	}
	if data, err := os.ReadFile(dst + ".tmp"); err != nil || string(data) != "other" {
		t.Fatalf("other staging file changed: %q, %v", data, err)
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 2 {
		t.Fatalf("unexpected files after failed rename: %v, %v", entries, err)
	}
}

func TestSaveNV12AsPNG(t *testing.T) {
	const w, h = 16, 12
	yPlane := make([]byte, w*h)
	for i := range yPlane {
		yPlane[i] = 128
	}
	uvPlane := make([]byte, w*(h/2))
	for i := 0; i < len(uvPlane); i += 2 {
		uvPlane[i] = 128
		uvPlane[i+1] = 128
	}

	outPath := filepath.Join(t.TempDir(), "shots", "frame.png")
	if err := SaveNV12AsPNG(outPath, w, h, w, w, yPlane, uvPlane); err != nil {
		t.Fatalf("SaveNV12AsPNG: %v", err)
	}
	f, err := os.Open(outPath)
	if err != nil {
		t.Fatalf("open output PNG: %v", err)
	}
	defer f.Close()
	img, err := png.Decode(f)
	if err != nil {
		t.Fatalf("png.Decode: %v", err)
	}
	if img.Bounds().Dx() != w || img.Bounds().Dy() != h {
		t.Fatalf("unexpected PNG bounds: %v", img.Bounds())
	}
}

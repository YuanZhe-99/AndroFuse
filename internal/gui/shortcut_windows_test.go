package gui

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
	"unicode/utf16"
)

// TestWriteShortcut validates a real Shell Link in an isolated folder without touching the user's desktop.
func TestWriteShortcut(t *testing.T) {
	dir := t.TempDir()
	id := shortcutID("fixture-phone", "fixture.app")
	if err := writeShortcut(dir, "Notes & tools", id); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "Notes & tools - AndroFuse.lnk"))
	if err != nil {
		t.Fatal(err)
	}
	var arg bytes.Buffer
	if err = binary.Write(&arg, binary.LittleEndian, utf16.Encode([]rune("--open-app="+id))); err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(raw, arg.Bytes()) || id == shortcutID("fixture-other", "fixture.app") {
		t.Fatal("wrong shortcut identity")
	}
	if err = writeShortcut(dir, "Notes & tools", id); !os.IsExist(err) {
		t.Fatal("overwrote existing shortcut")
	}
}

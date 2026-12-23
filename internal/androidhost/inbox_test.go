package androidhost

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/YuanZhe-99/AndroFuse/internal/companion"
)

// TestPrivateInbox checks the storage boundary even if the caller omitted the wire validation.
func TestPrivateInbox(t *testing.T) {
	h := New(t.TempDir(), nil)
	dir := filepath.Join(h.stateDir, "inbox")
	if items, err := h.listInbox(); err != nil || len(items) != 0 {
		t.Fatal(items, err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "subfolder"), 0700); err != nil {
		t.Fatal(err)
	}
	data := []byte("fixture document")
	if err := os.WriteFile(filepath.Join(dir, "report.txt"), data, 0600); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(filepath.Join(dir, "oversize.bin"))
	if err != nil {
		t.Fatal(err)
	}
	if err = f.Truncate(companion.MaxFilePushBytes + 1); err != nil {
		f.Close()
		t.Fatal(err)
	}
	f.Close()
	if err = os.WriteFile(filepath.Join(h.stateDir, "outside.txt"), data, 0600); err != nil {
		t.Fatal(err)
	}
	if os.Symlink(filepath.Join(h.stateDir, "outside.txt"), filepath.Join(dir, "link.txt")) == nil {
		if _, err = h.readInbox("link.txt"); err == nil {
			t.Fatal("followed link")
		}
	}
	items, err := h.listInbox()
	if err != nil || len(items) != 1 || items[0].Name != "report.txt" {
		t.Fatal(items, err)
	}
	if got, err := h.readInbox("report.txt"); err != nil || !bytes.Equal(got, data) {
		t.Fatal("bad inbox read", err)
	}
	for _, name := range []string{"oversize.bin", "subfolder", "../outside.txt", `..\outside.txt`, "data:stream"} {
		if _, err = h.readInbox(name); err == nil {
			t.Fatalf("read %s", name)
		}
	}
}

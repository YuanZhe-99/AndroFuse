package androidhost

import (
	"errors"
	"os"
	"path/filepath"

	"github.com/YuanZhe-99/AndroFuse/internal/companion"
	"github.com/YuanZhe-99/MyGo-Helper/fsutil"
)

// listInbox exposes only regular children of the app's private transfer directory.
func (h *Host) listInbox() ([]companion.InboxEntry, error) {
	files, err := os.ReadDir(filepath.Join(h.stateDir, "inbox"))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var items []companion.InboxEntry
	for _, f := range files {
		if !f.Type().IsRegular() || !fsutil.SafePathComponent(f.Name()) {
			continue
		}
		info, err := f.Info()
		if err != nil || !info.Mode().IsRegular() || info.Size() > companion.MaxFilePushBytes {
			continue
		}
		items = append(items, companion.InboxEntry{Name: f.Name(), Size: info.Size(), Modified: info.ModTime().Unix()})
		if len(items) == 512 {
			break
		}
	}
	return items, nil
}

// readInbox refuses traversal, links and oversized files even when the directory changes.
func (h *Host) readInbox(name string) ([]byte, error) {
	if !fsutil.SafePathComponent(name) {
		return nil, os.ErrInvalid
	}
	root, err := os.OpenRoot(filepath.Join(h.stateDir, "inbox"))
	if err != nil {
		return nil, err
	}
	defer root.Close()
	return fsutil.ReadRegularFileInRoot(root, name, companion.MaxFilePushBytes)
}

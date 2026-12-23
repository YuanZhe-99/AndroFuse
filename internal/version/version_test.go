package version

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestVersionMatchesManifest(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "mygo.json"))
	if err != nil {
		t.Fatalf("read mygo.json: %v", err)
	}
	var manifest struct {
		Version string `json:"version"`
		Android struct {
			VersionCode int `json:"versionCode"`
		} `json:"android"`
	}
	if err := json.Unmarshal(data, &manifest); err != nil {
		t.Fatalf("parse mygo.json: %v", err)
	}
	if manifest.Version != Version {
		t.Fatalf("mygo.json version %q != version.Version %q", manifest.Version, Version)
	}
	var major, minor, patch int
	if _, err := fmt.Sscanf(Version, "%d.%d.%d", &major, &minor, &patch); err != nil {
		t.Fatal(err)
	}
	if want := major*10000 + minor*100 + patch; manifest.Android.VersionCode != want {
		t.Fatalf("Android versionCode = %d, want %d", manifest.Android.VersionCode, want)
	}
}

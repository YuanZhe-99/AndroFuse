package main

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/YuanZhe-99/AndroFuse/internal/scrcpy"
)

// buildAppServer adds the app-only display owner to the pinned scrcpy sources. No prebuilt server is modified.
func buildAppServer(root, sdk, javac string) error {
	raw, err := os.ReadFile(filepath.Join(root, ".dev", "cache", "scrcpy-source-v5.0.1.zip"))
	if err != nil {
		return err
	}
	if fmt.Sprintf("%x", sha256.Sum256(raw)) != "79cd9d6eaf874f41cbff081014ddc15a4e4a3e156c7b338dd199b3bcb701302d" {
		return fmt.Errorf("unexpected scrcpy source archive")
	}
	z, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		return err
	}
	work := filepath.Join(root, "build", "app-server")
	if err = os.RemoveAll(work); err != nil {
		return err
	}
	for _, file := range z.File {
		if file.Name == "scrcpy-5.0.1/LICENSE" {
			license, err := fs.ReadFile(z, file.Name)
			if err != nil {
				return err
			}
			if err = os.MkdirAll(filepath.Join(root, "resources", "licenses"), 0755); err != nil {
				return err
			}
			if err = os.WriteFile(filepath.Join(root, "resources", "licenses", "scrcpy-LICENSE.txt"), license, 0644); err != nil {
				return err
			}
			continue
		}
		name, ok := strings.CutPrefix(file.Name, "scrcpy-5.0.1/server/src/main/")
		if !ok || !fs.ValidPath(name) || !(strings.HasSuffix(name, ".java") || strings.HasSuffix(name, ".aidl")) {
			continue
		}
		dest := filepath.Join(work, name)
		if err = os.MkdirAll(filepath.Dir(dest), 0755); err != nil {
			return err
		}
		r, err := file.Open()
		if err != nil {
			return err
		}
		data, err := io.ReadAll(r)
		r.Close()
		if err != nil {
			return err
		}
		src := string(data)
		original := src
		switch filepath.Base(name) {
		case "NewDisplayCapture.java":
			start := strings.Index(src, "            int flags = VIRTUAL_DISPLAY_FLAG_PUBLIC")
			end := strings.Index(src, "            setCurrentVirtualDisplay(vd);")
			if start < 0 || end <= start {
				return fmt.Errorf("unexpected display creation site")
			}
			src = src[:start] + `            VirtualDisplay vd = AppDisplay.create(surface, displaySize.getWidth(), displaySize.getHeight(), dpi);
` + src[end:]
			src = strings.Replace(src, "virtualDisplay.release();", "AppDisplay.close();", 1)
			src = strings.Replace(src, "vdListener.onNewVirtualDisplay(virtualDisplay.getDisplay().getDisplayId(), positionMapper);", "vdListener.onNewVirtualDisplay(virtualDisplay.getDisplay().getDisplayId(), positionMapper);\n            AppDisplay.ready();", 1)
		case "Controller.java":
			src = strings.Replace(src, "int type = msg.getType();", `int type = msg.getType();
        if (!com.genymobile.scrcpy.video.AppDisplay.allow(type, msg.getKeycode(), msg.getText())) return true;`, 1)
			src = strings.Replace(src, "Device.startApp(app.getPackageName(), startAppDisplayId, forceStopBeforeStart);", `if (com.genymobile.scrcpy.video.AppDisplay.canLaunch(app.getPackageName(), startAppDisplayId)) {
            Device.startApp(app.getPackageName(), startAppDisplayId, false);
        }`, 1)
		case "Server.java":
			oldAudio := `                AudioSource audioSource = options.getAudioSource();
                AudioCapture audioCapture;
                if (audioSource.isDirect()) {
                    audioCapture = new AudioDirectCapture(audioSource);
                } else {
                    audioCapture = new AudioPlaybackCapture(options.getAudioDup());
                }`
			if !strings.Contains(src, oldAudio) {
				return fmt.Errorf("unexpected audio capture site")
			}
			src = strings.Replace(src, oldAudio, `                AudioCapture audioCapture = com.genymobile.scrcpy.video.AppDisplay.audioCapture();`, 1)
		}
		if src != original {
			src += "\n// Modified by AndroFuse for isolated per-application display sessions.\n"
		}
		if err = os.WriteFile(dest, []byte(src), 0644); err != nil {
			return err
		}
	}
	bt := filepath.Join(sdk, "build-tools", "36.0.0")
	platform := filepath.Join(sdk, "platforms", "android-36")
	android := filepath.Join(platform, "android.jar")
	aidl := filepath.Join(bt, "aidl")
	if runtime.GOOS == "windows" {
		aidl += ".exe"
	}
	gen := filepath.Join(work, "gen")
	classes := filepath.Join(work, "classes")
	if err = os.MkdirAll(classes, 0755); err != nil {
		return err
	}
	pkg := filepath.Join(gen, "com", "genymobile", "scrcpy")
	if err = os.MkdirAll(pkg, 0755); err != nil {
		return err
	}
	if err = os.WriteFile(filepath.Join(pkg, "BuildConfig.java"), []byte(`package com.genymobile.scrcpy; public class BuildConfig { public static final boolean DEBUG=false; public static final String VERSION_NAME="5.0.1"; }`), 0644); err != nil {
		return err
	}
	aidlRoot := filepath.Join(work, "aidl")
	if err = filepath.WalkDir(aidlRoot, func(path string, d fs.DirEntry, e error) error {
		if e != nil || !strings.HasSuffix(path, ".aidl") {
			return e
		}
		args := []string{"-o" + gen, "-I" + aidlRoot}
		if strings.Contains(d.Name(), "Window") {
			args = append(args, "-p"+filepath.Join(platform, "framework.aidl"))
		}
		return runTool(aidl, append(args, path)...)
	}); err != nil {
		return err
	}
	var sources strings.Builder
	for _, dir := range []string{filepath.Join(work, "java"), gen, filepath.Join(root, "server", "appdisplay")} {
		if err = filepath.WalkDir(dir, func(path string, d fs.DirEntry, e error) error {
			if e == nil && strings.HasSuffix(path, ".java") {
				fmt.Fprintf(&sources, "\"%s\"\n", filepath.ToSlash(path))
			}
			return e
		}); err != nil {
			return err
		}
	}
	args := filepath.Join(work, "sources.txt")
	if err = os.WriteFile(args, []byte(sources.String()), 0644); err != nil {
		return err
	}
	if err = runTool(javac, "-encoding", "UTF-8", "-source", "8", "-target", "8", "-bootclasspath", android, "-cp", filepath.Join(bt, "core-lambda-stubs.jar")+string(os.PathListSeparator)+gen, "-d", classes, "@"+args); err != nil {
		return err
	}
	tools := filepath.Dir(javac)
	input := filepath.Join(work, "input.jar")
	if err = runTool(filepath.Join(tools, "jar"), "cf", input, "-C", classes, "."); err != nil {
		return err
	}
	out := filepath.Join(root, "build", "androfuse-app-server.jar")
	if err = runTool(filepath.Join(tools, "java"), "-cp", filepath.Join(bt, "lib", "d8.jar"), "com.android.tools.r8.D8", "--min-api", "30", "--lib", android, "--output", out, input); err != nil {
		return err
	}
	data, err := os.ReadFile(out)
	if err != nil {
		return err
	}
	digest := fmt.Sprintf("%x", sha256.Sum256(data))
	if digest != scrcpy.AppServerDigest {
		return fmt.Errorf("app server digest %s differs from pin, check JDK 17, SDK 36 and Build Tools 36.0.0", digest)
	}
	daemon, err := os.ReadFile(filepath.Join(root, "server", "dexhelper", "src", "com", "androfuse", "dexhelper", "Daemon.java"))
	if err != nil {
		return err
	}
	if !strings.Contains(string(daemon), `APP_SHA256 = "`+digest+`"`) {
		return fmt.Errorf("app server digest differs from daemon pin")
	}
	fmt.Printf("app server sha256 %s\n", digest)
	return nil
}

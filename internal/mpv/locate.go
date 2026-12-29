package mpv

import (
	"os"
	"path/filepath"
	"runtime"
)

func fileExists(path string) bool {
	st, err := os.Stat(path)
	return err == nil && !st.IsDir()
}

// LocateLibrary searches for libmpv in AppImage, next to executable, embedded cache, or returns "" for system lookup.
func LocateLibrary() (string, string) {
	var names []string
	if runtime.GOOS == "windows" {
		names = []string{"libmpv-2.dll", "mpv-2.dll"}
	} else {
		names = []string{"libmpv.so.2", "libmpv.so"}
	}

	// 1. AppImage ($APPDIR/usr/lib)
	if appDir := os.Getenv("APPDIR"); appDir != "" {
		for _, n := range names {
			p := filepath.Join(appDir, "usr", "lib", n)
			if fileExists(p) {
				return p, "appimage"
			}
		}
	}

	// 2. Adjacent to executable
	if exePath, err := os.Executable(); err == nil {
		exeDir := filepath.Dir(exePath)
		for _, dir := range []string{exeDir, filepath.Join(exeDir, "lib")} {
			for _, n := range names {
				p := filepath.Join(dir, n)
				if fileExists(p) {
					return p, "bundled"
				}
			}
		}
	}

	// 3. Embedded DLL (Windows single-file .exe with -tags embed_ffmpeg)
	if p, ok, err := extractEmbeddedLibmpv(); err == nil && ok {
		return p, "embedded"
	}

	// 4. Fallback to system loader (dlopen / LoadLibrary default search)
	return "", "system"
}

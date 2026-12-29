//go:build !windows

package ffmpeg

import (
	"os"
	"os/exec"
	"strings"
)

func hideWindow(cmd *exec.Cmd) {
	// When running inside a Linux AppImage, restore the host LD_LIBRARY_PATH
	// for child ffmpeg/ffprobe processes so host VAAPI GPU drivers (Mesa/Intel)
	// never collide with libmpv libraries bundled in $APPDIR/usr/lib.
	if orig, ok := os.LookupEnv("BITTRIM_ORIG_LD_LIBRARY_PATH"); ok {
		env := make([]string, 0, len(os.Environ()))
		for _, kv := range os.Environ() {
			if strings.HasPrefix(kv, "LD_LIBRARY_PATH=") {
				continue
			}
			env = append(env, kv)
		}
		if orig != "" {
			env = append(env, "LD_LIBRARY_PATH="+orig)
		}
		cmd.Env = env
	}
}

func nullDevice() string {
	return "/dev/null"
}

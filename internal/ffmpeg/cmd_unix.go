//go:build !windows

package ffmpeg

import "os/exec"

func hideWindow(cmd *exec.Cmd) {
	// No-op on Unix/Linux/macOS
}

func nullDevice() string {
	return "/dev/null"
}

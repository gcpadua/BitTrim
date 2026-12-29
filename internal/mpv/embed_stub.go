//go:build !embed_ffmpeg

package mpv

func extractEmbeddedLibmpv() (string, bool, error) {
	return "", false, nil
}

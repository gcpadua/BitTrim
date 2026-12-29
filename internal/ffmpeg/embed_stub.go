//go:build !embed_ffmpeg

package ffmpeg

func extractEmbeddedBinaries() (string, string, bool, error) {
	return "", "", false, nil
}

//go:build embed_ffmpeg

package ffmpeg

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

//go:embed embedded/ffmpeg.gz
var embeddedFFmpegGz []byte

//go:embed embedded/ffprobe.gz
var embeddedFFprobeGz []byte

func extractEmbeddedBinaries() (string, string, bool, error) {
	if len(embeddedFFmpegGz) == 0 || len(embeddedFFprobeGz) == 0 {
		return "", "", false, nil
	}

	h := sha256.New()
	h.Write(embeddedFFmpegGz)
	h.Write(embeddedFFprobeGz)
	hash := hex.EncodeToString(h.Sum(nil))[:16]

	cacheBase, err := os.UserCacheDir()
	if err != nil {
		cacheBase = os.TempDir()
	}
	binDir := filepath.Join(cacheBase, "BitTrim", "ffmpeg-"+hash)
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		return "", "", false, fmt.Errorf("create cache dir: %w", err)
	}

	ffPath := filepath.Join(binDir, exeName("ffmpeg"))
	fpPath := filepath.Join(binDir, exeName("ffprobe"))

	if !fileExists(ffPath) {
		if err := gunzipToFile(embeddedFFmpegGz, ffPath); err != nil {
			return "", "", false, fmt.Errorf("extract ffmpeg: %w", err)
		}
	}
	if !fileExists(fpPath) {
		if err := gunzipToFile(embeddedFFprobeGz, fpPath); err != nil {
			return "", "", false, fmt.Errorf("extract ffprobe: %w", err)
		}
	}

	return ffPath, fpPath, true, nil
}

func gunzipToFile(gzData []byte, dstPath string) error {
	zr, err := gzip.NewReader(bytes.NewReader(gzData))
	if err != nil {
		return err
	}
	defer zr.Close()

	tmpPath := dstPath + ".tmp"
	f, err := os.OpenFile(tmpPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}
	if _, err := io.Copy(f, zr); err != nil {
		f.Close()
		os.Remove(tmpPath)
		return err
	}
	if err := f.Close(); err != nil {
		os.Remove(tmpPath)
		return err
	}
	return os.Rename(tmpPath, dstPath)
}

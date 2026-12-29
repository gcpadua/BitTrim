//go:build embed_ffmpeg

package mpv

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

//go:embed embedded/libmpv.gz
var embeddedLibmpvGz []byte

func extractEmbeddedLibmpv() (string, bool, error) {
	if len(embeddedLibmpvGz) == 0 {
		return "", false, nil
	}

	sum := sha256.Sum256(embeddedLibmpvGz)
	hash := hex.EncodeToString(sum[:])[:16]

	cacheBase, err := os.UserCacheDir()
	if err != nil {
		cacheBase = os.TempDir()
	}
	dir := filepath.Join(cacheBase, "BitTrim", "mpv-"+hash)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", false, err
	}

	dst := filepath.Join(dir, "libmpv-2.dll")
	if fileExists(dst) {
		return dst, true, nil
	}

	zr, err := gzip.NewReader(bytes.NewReader(embeddedLibmpvGz))
	if err != nil {
		return "", false, err
	}
	defer zr.Close()

	tmp := dst + ".tmp"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return "", false, err
	}
	if _, err := io.Copy(f, zr); err != nil {
		f.Close()
		os.Remove(tmp)
		return "", false, fmt.Errorf("extract libmpv: %w", err)
	}
	if err := f.Close(); err != nil {
		os.Remove(tmp)
		return "", false, err
	}
	if err := os.Rename(tmp, dst); err != nil {
		return "", false, err
	}
	return dst, true, nil
}

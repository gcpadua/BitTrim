package server

import (
	"io"
	"net/http"
	"os"
	"path/filepath"
	"testing"
)

func TestMediaServer_RangeRequestAndAuth(t *testing.T) {
	srv, err := Start()
	if err != nil {
		t.Fatalf("Start failed: %v", err)
	}
	defer srv.Close()

	tmpFile := filepath.Join(t.TempDir(), "test.bin")
	payload := []byte("0123456789abcdefghij")
	if err := os.WriteFile(tmpFile, payload, 0o644); err != nil {
		t.Fatalf("write tmp file: %v", err)
	}

	url := srv.Register(tmpFile)

	req, _ := http.NewRequest("GET", url, nil)
	req.Header.Set("Range", "bytes=5-9")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("GET range failed: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusPartialContent {
		t.Fatalf("expected 206 Partial Content, got %d", resp.StatusCode)
	}
	body, _ := io.ReadAll(resp.Body)
	if string(body) != "56789" {
		t.Fatalf("expected '56789', got %q", string(body))
	}

	// Invalid token must return 403
	badResp, err := http.Get(srv.baseURL + "/media/f1.bin?token=wrong")
	if err != nil {
		t.Fatalf("bad token request failed: %v", err)
	}
	badResp.Body.Close()
	if badResp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 Forbidden, got %d", badResp.StatusCode)
	}
}

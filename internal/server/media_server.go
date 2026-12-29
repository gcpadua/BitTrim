package server

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sync"
)

// MediaServer serves local video files and thumbnails over 127.0.0.1 with full HTTP Range support.
type MediaServer struct {
	mu       sync.RWMutex
	token    string
	baseURL  string
	files    map[string]string
	listener net.Listener
	srv      *http.Server
	seq      int
}

// Start binds an ephemeral localhost port and starts serving registered media files.
func Start() (*MediaServer, error) {
	tokBytes := make([]byte, 16)
	if _, err := rand.Read(tokBytes); err != nil {
		return nil, err
	}
	token := hex.EncodeToString(tokBytes)

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}

	ms := &MediaServer{
		token:    token,
		baseURL:  fmt.Sprintf("http://%s", ln.Addr().String()),
		files:    make(map[string]string),
		listener: ln,
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/media/", ms.handleMedia)

	ms.srv = &http.Server{Handler: mux}
	go ms.srv.Serve(ln)
	return ms, nil
}

// Register adds a local file path and returns its authenticated localhost URL.
func (ms *MediaServer) Register(filePath string) string {
	ms.mu.Lock()
	defer ms.mu.Unlock()
	ms.seq++
	id := fmt.Sprintf("f%d%s", ms.seq, filepath.Ext(filePath))
	ms.files[id] = filePath
	return fmt.Sprintf("%s/media/%s?token=%s", ms.baseURL, id, ms.token)
}

func (ms *MediaServer) handleMedia(w http.ResponseWriter, r *http.Request) {
	// Allow Wails webview origin to read media cleanly
	w.Header().Set("Access-Control-Allow-Origin", "*")
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusNoContent)
		return
	}

	if r.URL.Query().Get("token") != ms.token {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}

	id := filepath.Base(r.URL.Path)
	ms.mu.RLock()
	filePath, ok := ms.files[id]
	ms.mu.RUnlock()
	if !ok {
		http.NotFound(w, r)
		return
	}

	f, err := os.Open(filePath)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()

	st, err := f.Stat()
	if err != nil {
		http.NotFound(w, r)
		return
	}

	http.ServeContent(w, r, st.Name(), st.ModTime(), f)
}

// Close shuts down the local media server.
func (ms *MediaServer) Close() {
	if ms.srv != nil {
		_ = ms.srv.Close()
	}
}

package mpv

/*
#cgo linux LDFLAGS: -ldl
#include "mpv_bridge.h"
#include <stdlib.h>
*/
import "C"

import (
	"fmt"
	"unsafe"
)

// Player wraps a dynamically loaded libmpv instance rendering into an OpenGL texture.
type Player struct {
	ctx *C.bt_mpv_ctx
}

// NewPlayer loads libmpv (from bundled/embedded path or system fallback) and initializes mpv.
func NewPlayer() (*Player, error) {
	libPath, _ := LocateLibrary()

	var cPath *C.char
	if libPath != "" {
		cPath = C.CString(libPath)
		defer C.free(unsafe.Pointer(cPath))
	}

	errBuf := make([]byte, 512)
	ctx := C.bt_mpv_create(cPath, (*C.char)(unsafe.Pointer(&errBuf[0])), C.int(len(errBuf)))
	if ctx == nil {
		return nil, fmt.Errorf("libmpv init failed: %s", C.GoString((*C.char)(unsafe.Pointer(&errBuf[0]))))
	}
	return &Player{ctx: ctx}, nil
}

// InitGL initializes mpv's OpenGL render context. Must be called on the UI/OpenGL thread.
func (p *Player) InitGL() error {
	if p == nil || p.ctx == nil {
		return fmt.Errorf("player not initialized")
	}
	errBuf := make([]byte, 512)
	rc := C.bt_mpv_init_gl(p.ctx, (*C.char)(unsafe.Pointer(&errBuf[0])), C.int(len(errBuf)))
	if rc != 0 {
		return fmt.Errorf("libmpv OpenGL init failed: %s", C.GoString((*C.char)(unsafe.Pointer(&errBuf[0]))))
	}
	return nil
}

// LoadFile opens a video file in mpv (paused on frame 0).
func (p *Player) LoadFile(path string) error {
	if p == nil || p.ctx == nil {
		return fmt.Errorf("player not initialized")
	}
	cPath := C.CString(path)
	defer C.free(unsafe.Pointer(cPath))
	if rc := C.bt_mpv_load_file(p.ctx, cPath); rc < 0 {
		return fmt.Errorf("mpv loadfile failed (code %d)", int(rc))
	}
	return nil
}

// Stop stops playback and clears the currently loaded video.
func (p *Player) Stop() {
	if p == nil || p.ctx == nil {
		return
	}
	C.bt_mpv_stop(p.ctx)
}

func (p *Player) SetPaused(paused bool) {
	if p == nil || p.ctx == nil {
		return
	}
	v := 0
	if paused {
		v = 1
	}
	C.bt_mpv_set_pause(p.ctx, C.int(v))
}

func (p *Player) IsPaused() bool {
	if p == nil || p.ctx == nil {
		return true
	}
	return C.bt_mpv_get_pause(p.ctx) != 0
}

func (p *Player) TogglePause() {
	p.SetPaused(!p.IsPaused())
}

func (p *Player) Seek(seconds float64) {
	if p == nil || p.ctx == nil {
		return
	}
	C.bt_mpv_seek(p.ctx, C.double(seconds))
}

func (p *Player) SeekFast(seconds float64) {
	if p == nil || p.ctx == nil {
		return
	}
	C.bt_mpv_seek_fast(p.ctx, C.double(seconds))
}

func (p *Player) FrameStep(forward bool) {
	if p == nil || p.ctx == nil {
		return
	}
	v := 0
	if forward {
		v = 1
	}
	C.bt_mpv_frame_step(p.ctx, C.int(v))
}

func (p *Player) SetVolume(percent float64) {
	if p == nil || p.ctx == nil {
		return
	}
	C.bt_mpv_set_volume(p.ctx, C.double(percent))
}

func (p *Player) Position() float64 {
	if p == nil || p.ctx == nil {
		return 0
	}
	return float64(C.bt_mpv_get_time_pos(p.ctx))
}

func (p *Player) Duration() float64 {
	if p == nil || p.ctx == nil {
		return 0
	}
	return float64(C.bt_mpv_get_duration(p.ctx))
}

func (p *Player) PollEvents() {
	if p == nil || p.ctx == nil {
		return
	}
	C.bt_mpv_poll_events(p.ctx)
}

// RenderFrame renders the latest video frame into an OpenGL texture of size (width x height)
// and returns the OpenGL texture ID for ImGui::Image.
func (p *Player) RenderFrame(width, height int) uint32 {
	if p == nil || p.ctx == nil {
		return 0
	}
	return uint32(C.bt_mpv_render_gl(p.ctx, C.int(width), C.int(height)))
}

func (p *Player) Destroy() {
	if p == nil || p.ctx == nil {
		return
	}
	C.bt_mpv_destroy(p.ctx)
	p.ctx = nil
}

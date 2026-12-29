package mpv

import "testing"

func TestNewPlayer_DynamicLoad(t *testing.T) {
	p, err := NewPlayer()
	if err != nil {
		t.Skipf("libmpv not available in test environment: %v", err)
	}
	defer p.Destroy()

	p.SetPaused(true)
	if !p.IsPaused() {
		t.Fatalf("expected player to be paused")
	}
	p.SetVolume(80)
	p.PollEvents()
}

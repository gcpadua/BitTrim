package ui

import (
	_ "embed"
	"unsafe"

	"github.com/AllenDang/cimgui-go/imgui"
)

// Open-source bundled fonts:
// - Roboto-Regular.ttf (Apache License 2.0)
// - fa-solid-900.ttf (Font Awesome 6 Free Solid, SIL OFL 1.1 / CC BY 4.0)

//go:embed assets/Roboto-Regular.ttf
var robotoTTF []byte

//go:embed assets/fa-solid-900.ttf
var faSolidTTF []byte

// Font Awesome 6 Free Solid Unicode codepoints
const (
	IconFilm      = "\uf008"
	IconUpload    = "\uf093"
	IconFolder    = "\uf07c"
	IconPlay      = "\uf04b"
	IconPause     = "\uf04c"
	IconStepBack  = "\uf048"
	IconStepFwd   = "\uf051"
	IconScissors  = "\uf0c4"
	IconRepeat    = "\uf363"
	IconVolume    = "\uf028"
	IconLock      = "\uf023"
	IconBolt      = "\uf0e7"
	IconMicrochip = "\uf2db"
	IconDownload  = "\uf019"
	IconCheck     = "\uf00c"
	IconWarning   = "\uf071"
	IconXmark     = "\uf00d"
	IconArrowLeft = "\uf060"
	IconGauge     = "\uf624"
	IconSliders   = "\uf1de"
)

// loadFonts registers Roboto + merged Font Awesome 6 Free Solid icons in Dear ImGui's font atlas.
func (a *App) loadFonts() {
	io := imgui.CurrentIO()
	atlas := io.Fonts()
	atlas.Clear()

	// Base UI font (16px Roboto)
	baseCfg := imgui.NewFontConfig()
	baseCfg.SetFontDataOwnedByAtlas(false)
	a.fontRegular = atlas.AddFontFromMemoryTTFV(
		uintptr(unsafe.Pointer(&robotoTTF[0])),
		int32(len(robotoTTF)),
		16.5,
		baseCfg,
		nil,
	)

	// Merge Font Awesome 6 Solid into base font
	iconCfg := imgui.NewFontConfig()
	iconCfg.SetFontDataOwnedByAtlas(false)
	iconCfg.SetMergeMode(true)
	iconCfg.SetPixelSnapH(true)
	iconCfg.SetGlyphMinAdvanceX(15.0)
	atlas.AddFontFromMemoryTTFV(
		uintptr(unsafe.Pointer(&faSolidTTF[0])),
		int32(len(faSolidTTF)),
		14.5,
		iconCfg,
		nil,
	)

	// Larger title font (28px Roboto + FA merged) for the Drop Screen
	titleCfg := imgui.NewFontConfig()
	titleCfg.SetFontDataOwnedByAtlas(false)
	a.fontTitle = atlas.AddFontFromMemoryTTFV(
		uintptr(unsafe.Pointer(&robotoTTF[0])),
		int32(len(robotoTTF)),
		28.0,
		titleCfg,
		nil,
	)

	titleIconCfg := imgui.NewFontConfig()
	titleIconCfg.SetFontDataOwnedByAtlas(false)
	titleIconCfg.SetMergeMode(true)
	titleIconCfg.SetPixelSnapH(true)
	atlas.AddFontFromMemoryTTFV(
		uintptr(unsafe.Pointer(&faSolidTTF[0])),
		int32(len(faSolidTTF)),
		26.0,
		titleIconCfg,
		nil,
	)
}

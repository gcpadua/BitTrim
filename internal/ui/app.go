package ui

import (
	"context"
	"fmt"
	"math"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"

	"github.com/AllenDang/cimgui-go/imgui"
	"github.com/gcpadua/BitTrim/internal/ffmpeg"
	"github.com/gcpadua/BitTrim/internal/mpv"
	"github.com/ncruces/zenity"
)

type dragTarget int

const (
	dragNone dragTarget = iota
	dragStart
	dragEnd
	dragSeek
)

// App holds all state for the native Dear ImGui + libmpv BitTrim application.
type App struct {
	mu sync.Mutex

	// FFmpeg backend
	bins    ffmpeg.Binaries
	binsErr error
	caps    ffmpeg.Capabilities

	// libmpv player
	player    *mpv.Player
	playerErr error
	glReady   bool

	// Loaded video state
	hasVideo     bool
	videoInfo    ffmpeg.VideoInfo
	duration     float64
	currentTime  float64
	trimStart    float64
	trimEnd      float64
	loopTrim     bool
	volume       float32
	pendingDrop  string
	statusToast  string

	// Timeline drag state
	dragging dragTarget

	// Encoding controls
	codec            ffmpeg.Codec
	useHW            bool
	lockMode         string // "size" | "bitrate"
	selectedPreset   int    // 0..4 = presets, 5 = custom
	targetSizeMB     float64
	customSizeMB     float64
	lockedBitrate    int32
	audioIdx         int32
	resIdx           int32

	// Export state
	exporting      bool
	exportModal    bool
	exportCancel   context.CancelFunc
	exportProgress ffmpeg.ProgressUpdate
	exportDone     *ffmpeg.ExportResult
	exportErr      string
}

var (
	audioOptions = []struct {
		label string
		kbps  int
	}{
		{"192 kbps (Alta)", 192},
		{"128 kbps (Padrao)", 128},
		{"96 kbps (Compacto)", 96},
		{"64 kbps (Voz)", 64},
		{"Sem audio (Mudo)", 0},
	}

	resOptions = []struct {
		label  string
		height int
	}{
		{"Original", 0},
		{"1080p (max)", 1080},
		{"720p (max)", 720},
		{"480p (max)", 480},
	}
)

// NewApp initializes FFmpeg detection and the libmpv player.
func NewApp() *App {
	a := &App{
		loopTrim:       true,
		volume:         100,
		codec:          ffmpeg.CodecH264,
		useHW:          true,
		lockMode:       "size",
		selectedPreset: 0, // Discord Free (10 MB)
		targetSizeMB:   10,
		customSizeMB:   25,
		lockedBitrate:  3000,
		audioIdx:       1, // 128 kbps
		resIdx:         0, // Original
	}

	bins, err := ffmpeg.Locate()
	if err != nil {
		a.binsErr = err
	} else {
		a.bins = bins
		a.caps = ffmpeg.DetectCapabilities(context.Background(), bins)
	}

	p, err := mpv.NewPlayer()
	if err != nil {
		a.playerErr = err
	} else {
		a.player = p
	}

	return a
}

// ApplyTheme configures a clean dark studio Dear ImGui theme.
func (a *App) ApplyTheme() {
	style := imgui.CurrentStyle()
	style.SetWindowRounding(0)
	style.SetChildRounding(10)
	style.SetFrameRounding(7)
	style.SetPopupRounding(10)
	style.SetScrollbarRounding(8)
	style.SetGrabRounding(6)
	style.SetTabRounding(7)
	style.SetWindowBorderSize(0)
	style.SetChildBorderSize(1)
	style.SetFrameBorderSize(0)
	style.SetWindowPadding(imgui.NewVec2(14, 12))
	style.SetFramePadding(imgui.NewVec2(10, 6))
	style.SetItemSpacing(imgui.NewVec2(8, 8))

	colors := style.Colors()
	colors[imgui.ColText] = imgui.NewVec4(0.93, 0.95, 0.97, 1.0)
	colors[imgui.ColTextDisabled] = imgui.NewVec4(0.58, 0.63, 0.72, 1.0)
	colors[imgui.ColWindowBg] = imgui.NewVec4(0.06, 0.07, 0.09, 1.0)
	colors[imgui.ColChildBg] = imgui.NewVec4(0.09, 0.10, 0.14, 1.0)
	colors[imgui.ColPopupBg] = imgui.NewVec4(0.10, 0.11, 0.16, 0.98)
	colors[imgui.ColBorder] = imgui.NewVec4(0.17, 0.20, 0.28, 1.0)
	colors[imgui.ColFrameBg] = imgui.NewVec4(0.12, 0.14, 0.20, 1.0)
	colors[imgui.ColFrameBgHovered] = imgui.NewVec4(0.16, 0.19, 0.27, 1.0)
	colors[imgui.ColFrameBgActive] = imgui.NewVec4(0.20, 0.24, 0.34, 1.0)
	colors[imgui.ColButton] = imgui.NewVec4(0.15, 0.18, 0.25, 1.0)
	colors[imgui.ColButtonHovered] = imgui.NewVec4(0.22, 0.26, 0.36, 1.0)
	colors[imgui.ColButtonActive] = imgui.NewVec4(0.36, 0.55, 1.0, 1.0)
	colors[imgui.ColHeader] = imgui.NewVec4(0.20, 0.30, 0.52, 0.75)
	colors[imgui.ColHeaderHovered] = imgui.NewVec4(0.28, 0.42, 0.72, 0.85)
	colors[imgui.ColHeaderActive] = imgui.NewVec4(0.36, 0.55, 1.0, 1.0)
	colors[imgui.ColSliderGrab] = imgui.NewVec4(0.36, 0.55, 1.0, 1.0)
	colors[imgui.ColSliderGrabActive] = imgui.NewVec4(0.48, 0.65, 1.0, 1.0)
	colors[imgui.ColCheckMark] = imgui.NewVec4(0.36, 0.55, 1.0, 1.0)
	colors[imgui.ColPlotHistogram] = imgui.NewVec4(0.36, 0.55, 1.0, 1.0)
	style.SetColors(&colors)
}

// QueueDroppedFile is called from GLFW's file-drop callback.
func (a *App) QueueDroppedFile(path string) {
	a.mu.Lock()
	a.pendingDrop = path
	a.mu.Unlock()
}

// Destroy releases libmpv and cancels any active export.
func (a *App) Destroy() {
	a.cancelExport()
	if a.player != nil {
		a.player.Destroy()
		a.player = nil
	}
}

func (a *App) ensureGL() {
	if a.glReady || a.player == nil {
		return
	}
	if err := a.player.InitGL(); err != nil {
		a.playerErr = err
	} else {
		a.glReady = true
		a.player.SetVolume(float64(a.volume))
	}
}

// Render is called every frame by the GLFW backend loop.
func (a *App) Render() {
	a.ensureGL()

	// Process dropped file on main thread
	a.mu.Lock()
	dropped := a.pendingDrop
	a.pendingDrop = ""
	a.mu.Unlock()
	if dropped != "" {
		a.loadVideo(dropped)
	}

	// Poll mpv events & enforce trim loop
	if a.player != nil {
		a.player.PollEvents()
		if a.hasVideo {
			pos := a.player.Position()
			if pos >= 0 {
				a.currentTime = pos
			}
			if a.duration <= 0 {
				if d := a.player.Duration(); d > 0 {
					a.duration = d
					a.trimEnd = d
				}
			}
			if a.loopTrim && !a.player.IsPaused() && a.trimEnd > a.trimStart {
				if a.currentTime >= a.trimEnd {
					a.player.Seek(a.trimStart)
				}
			}
		}
	}

	// Full-viewport borderless host window
	vp := imgui.MainViewport()
	imgui.SetNextWindowPos(vp.Pos())
	imgui.SetNextWindowSize(vp.Size())
	flags := imgui.WindowFlagsNoDecoration |
		imgui.WindowFlagsNoMove |
		imgui.WindowFlagsNoResize |
		imgui.WindowFlagsNoSavedSettings |
		imgui.WindowFlagsNoBringToFrontOnFocus

	imgui.BeginV("##BitTrimMain", nil, flags)
	if !a.hasVideo {
		a.renderDropScreen()
	} else {
		a.handleHotkeys()
		a.renderEditorScreen()
	}

	if a.exportModal {
		a.renderExportModal()
	}
	imgui.End()
}

func (a *App) renderDropScreen() {
	avail := imgui.ContentRegionAvail()
	cardW := float32(math.Min(560, float64(avail.X-40)))
	cardH := float32(340)
	startX := (avail.X - cardW) * 0.5
	startY := (avail.Y - cardH) * 0.5
	if startX < 10 {
		startX = 10
	}
	if startY < 10 {
		startY = 10
	}

	imgui.SetCursorPos(imgui.NewVec2(startX, startY))
	imgui.BeginChildStrV("##DropCard", imgui.NewVec2(cardW, cardH), imgui.ChildFlagsBorders, 0)

	centerText := func(text string, muted bool) {
		tw := imgui.CalcTextSize(text).X
		imgui.SetCursorPosX((cardW - tw) * 0.5)
		if muted {
			imgui.TextDisabled(text)
		} else {
			imgui.TextUnformatted(text)
		}
	}

	imgui.Dummy(imgui.NewVec2(0, 26))
	imgui.PushStyleColorVec4(imgui.ColText, imgui.NewVec4(0.36, 0.55, 1.0, 1.0))
	centerText("BitTrim", false)
	imgui.PopStyleColor()

	imgui.Dummy(imgui.NewVec2(0, 18))
	centerText("Arraste seu video aqui", false)
	imgui.Dummy(imgui.NewVec2(0, 4))
	centerText("ou clique abaixo para selecionar um arquivo do computador", true)

	imgui.Dummy(imgui.NewVec2(0, 22))
	btnW := float32(220)
	imgui.SetCursorPosX((cardW - btnW) * 0.5)
	a.pushAccentButton()
	if imgui.ButtonV("Selecionar Video", imgui.NewVec2(btnW, 44)) {
		a.openFileDialog()
	}
	a.popAccentButton()

	imgui.Dummy(imgui.NewVec2(0, 22))
	centerText("MP4  |  MKV  |  MOV  |  WEBM  |  AVI  |  H.264  |  H.265  |  AV1", true)

	imgui.Dummy(imgui.NewVec2(0, 18))
	statusLine := a.systemStatusText()
	if a.binsErr != nil || a.playerErr != nil {
		imgui.PushStyleColorVec4(imgui.ColText, imgui.NewVec4(0.97, 0.44, 0.44, 1.0))
		centerText(statusLine, false)
		imgui.PopStyleColor()
	} else {
		imgui.PushStyleColorVec4(imgui.ColText, imgui.NewVec4(0.20, 0.83, 0.60, 1.0))
		centerText(statusLine, false)
		imgui.PopStyleColor()
	}

	if a.statusToast != "" {
		imgui.Dummy(imgui.NewVec2(0, 8))
		imgui.PushStyleColorVec4(imgui.ColText, imgui.NewVec4(0.98, 0.75, 0.14, 1.0))
		centerText(a.statusToast, false)
		imgui.PopStyleColor()
	}

	imgui.EndChild()
}

func (a *App) renderEditorScreen() {
	// ---- 1. TOP BAR ABOVE PLAYER: Open Another + File Info + Codec Selector ----
	imgui.BeginChildStrV("##TopBar", imgui.NewVec2(0, 46), imgui.ChildFlagsBorders, imgui.WindowFlagsNoScrollbar)
	if imgui.Button("<- Trocar Video") {
		a.openFileDialog()
	}
	imgui.SameLine()
	infoText := fmt.Sprintf("%s  (%dx%d | %s | %.1f MB)",
		a.videoInfo.FileName, a.videoInfo.Width, a.videoInfo.Height,
		strings.ToUpper(a.videoInfo.VideoCodec), a.videoInfo.FileSizeMB)
	imgui.TextDisabled(infoText)

	// Right-aligned Codec Selector above the player
	codecBarWidth := float32(430)
	rightX := imgui.ContentRegionAvail().X + imgui.CursorPosX() - codecBarWidth
	if rightX > imgui.CursorPosX()+12 {
		imgui.SameLine()
		imgui.SetCursorPosX(rightX)
	} else {
		imgui.SameLine()
	}

	imgui.TextUnformatted("Codec:")
	imgui.SameLine()
	a.codecButton(ffmpeg.CodecH264, "H.264")
	imgui.SameLine()
	a.codecButton(ffmpeg.CodecH265, "H.265")
	imgui.SameLine()
	a.codecButton(ffmpeg.CodecAV1, "AV1")
	imgui.SameLine()
	imgui.Checkbox("GPU", &a.useHW)
	imgui.EndChild()

	// ---- 2. VIDEO PLAYER + TIMELINE ----
	deckHeight := float32(205)
	avail := imgui.ContentRegionAvail()
	playerAreaH := avail.Y - deckHeight - 10
	if playerAreaH < 220 {
		playerAreaH = 220
	}

	imgui.BeginChildStrV("##PlayerStage", imgui.NewVec2(0, playerAreaH), imgui.ChildFlagsBorders, imgui.WindowFlagsNoScrollbar)
	stageAvail := imgui.ContentRegionAvail()
	transportAndTimelineH := float32(126)
	vidBoxH := stageAvail.Y - transportAndTimelineH
	if vidBoxH < 120 {
		vidBoxH = 120
	}

	// Calculate aspect-ratio-fitted video rect
	vidW := stageAvail.X
	vidH := vidBoxH
	if a.videoInfo.Width > 0 && a.videoInfo.Height > 0 {
		aspect := float32(a.videoInfo.Width) / float32(a.videoInfo.Height)
		if vidW/vidH > aspect {
			vidW = vidH * aspect
		} else {
			vidH = vidW / aspect
		}
	}

	offsetX := (stageAvail.X - vidW) * 0.5
	offsetY := (vidBoxH - vidH) * 0.5
	cursorBefore := imgui.CursorPos()

	if a.player != nil && a.glReady {
		texID := a.player.RenderFrame(int(vidW), int(vidH))
		if texID != 0 {
			imgui.SetCursorPos(imgui.NewVec2(cursorBefore.X+offsetX, cursorBefore.Y+offsetY))
			imgui.Image(*imgui.NewTextureRefTextureID(imgui.TextureID(texID)), imgui.NewVec2(vidW, vidH))
			if imgui.IsItemClicked() {
				a.togglePlay()
			}
		}
	} else {
		imgui.SetCursorPos(imgui.NewVec2(cursorBefore.X+20, cursorBefore.Y+vidBoxH*0.45))
		imgui.TextDisabled("Preview libmpv indisponivel (voce ainda pode cortar e exportar normalmente)")
	}

	imgui.SetCursorPos(imgui.NewVec2(cursorBefore.X, cursorBefore.Y+vidBoxH+6))

	// Transport bar
	playLabel := " Play "
	if a.player != nil && !a.player.IsPaused() {
		playLabel = "Pause "
	}
	a.pushAccentButton()
	if imgui.Button(playLabel) {
		a.togglePlay()
	}
	a.popAccentButton()

	imgui.SameLine()
	if imgui.Button("< Frame") && a.player != nil {
		a.player.SetPaused(true)
		a.player.FrameStep(false)
	}
	imgui.SameLine()
	if imgui.Button("Frame >") && a.player != nil {
		a.player.SetPaused(true)
		a.player.FrameStep(true)
	}
	imgui.SameLine()
	if imgui.Button("[ Inicio") {
		if a.currentTime < a.trimEnd-0.1 {
			a.trimStart = a.currentTime
		}
	}
	imgui.SameLine()
	if imgui.Button("Fim ]") {
		if a.currentTime > a.trimStart+0.1 {
			a.trimEnd = a.currentTime
		}
	}
	imgui.SameLine()
	imgui.Checkbox("Loop no corte", &a.loopTrim)

	imgui.SameLine()
	clipDur := math.Max(0, a.trimEnd-a.trimStart)
	imgui.TextUnformatted(fmt.Sprintf("   %s / %s  |  Clipe: %s",
		formatTime(a.currentTime), formatTime(a.duration), formatTime(clipDur)))

	imgui.SameLine()
	imgui.SetNextItemWidth(100)
	if imgui.SliderFloat("Vol", &a.volume, 0, 100) && a.player != nil {
		a.player.SetVolume(float64(a.volume))
	}

	// Custom Dual-Handle Trim Timeline
	imgui.Dummy(imgui.NewVec2(0, 4))
	a.renderTimeline()

	imgui.EndChild()

	// ---- 3. BOTTOM CONTROL DECK: Lock Mode + Presets + Export ----
	imgui.BeginChildStrV("##ControlDeck", imgui.NewVec2(0, 0), 0, imgui.WindowFlagsNoScrollbar)
	deckAvail := imgui.ContentRegionAvail()
	leftW := deckAvail.X * 0.62

	// Left card: Lock Size vs Lock Bitrate
	imgui.BeginChildStrV("##LockCard", imgui.NewVec2(leftW, 0), imgui.ChildFlagsBorders, 0)
	imgui.TextUnformatted("Modo de Controle:")
	imgui.SameLine()
	if a.modeButton("Travar Tamanho", a.lockMode == "size") {
		a.lockMode = "size"
	}
	imgui.SameLine()
	if a.modeButton("Travar Bitrate", a.lockMode == "bitrate") {
		a.lockMode = "bitrate"
	}

	imgui.Separator()

	effAudio := a.effectiveAudioKbps()
	if a.lockMode == "size" {
		presets := ffmpeg.DefaultPresets()
		for i, p := range presets {
			if i > 0 {
				imgui.SameLine()
			}
			active := a.selectedPreset == i
			if active {
				a.pushAccentButton()
			}
			if imgui.Button(p.Label) {
				a.selectedPreset = i
				a.targetSizeMB = p.SizeMB
			}
			if active {
				a.popAccentButton()
			}
		}
		imgui.SameLine()
		customActive := a.selectedPreset == len(presets)
		if customActive {
			a.pushAccentButton()
		}
		if imgui.Button("Custom") {
			a.selectedPreset = len(presets)
			a.targetSizeMB = a.customSizeMB
		}
		if customActive {
			a.popAccentButton()
		}

		if a.selectedPreset == len(presets) {
			imgui.SetNextItemWidth(140)
			if imgui.InputDouble("Tamanho Alvo (MB)", &a.customSizeMB) {
				if a.customSizeMB < 0.5 {
					a.customSizeMB = 0.5
				}
				a.targetSizeMB = a.customSizeMB
			}
		}

		res := ffmpeg.CalculateVideoBitrate(a.targetSizeMB, clipDur, effAudio)
		imgui.Dummy(imgui.NewVec2(0, 6))
		imgui.PushStyleColorVec4(imgui.ColText, imgui.NewVec4(0.36, 0.55, 1.0, 1.0))
		imgui.TextUnformatted(fmt.Sprintf("Tamanho Travado: %.1f MB   -->   Bitrate de Video (automatico): %s",
			a.targetSizeMB, formatBitrate(res.VideoBitrateKbps)))
		imgui.PopStyleColor()

		if res.LowQualityWarn || res.ImpossibleTarget {
			imgui.PushStyleColorVec4(imgui.ColText, imgui.NewVec4(0.98, 0.75, 0.14, 1.0))
			imgui.TextUnformatted("Aviso: Bitrate muito baixo para esta duracao. Encurte o clipe ou reduza a resolucao.")
			imgui.PopStyleColor()
		}
	} else {
		imgui.SetNextItemWidth(leftW * 0.55)
		imgui.SliderInt("Bitrate (kbps)", &a.lockedBitrate, 200, 25000)
		imgui.SameLine()
		imgui.SetNextItemWidth(110)
		if imgui.InputInt("##ExactBitrate", &a.lockedBitrate) {
			if a.lockedBitrate < 50 {
				a.lockedBitrate = 50
			}
		}

		estMB := ffmpeg.EstimateFileSizeMB(int(a.lockedBitrate), effAudio, clipDur)
		imgui.Dummy(imgui.NewVec2(0, 10))
		imgui.PushStyleColorVec4(imgui.ColText, imgui.NewVec4(0.36, 0.55, 1.0, 1.0))
		imgui.TextUnformatted(fmt.Sprintf("Bitrate Travado: %s   -->   Tamanho Estimado: %.2f MB",
			formatBitrate(int(a.lockedBitrate)), estMB))
		imgui.PopStyleColor()
	}
	imgui.EndChild()

	// Right card: Audio, Resolution, Encoder Summary, Export Button
	imgui.SameLine()
	imgui.BeginChildStrV("##ExportCard", imgui.NewVec2(0, 0), imgui.ChildFlagsBorders, 0)

	imgui.SetNextItemWidth(-1)
	if imgui.BeginCombo("Audio", audioOptions[a.audioIdx].label) {
		for i, opt := range audioOptions {
			sel := int32(i) == a.audioIdx
			if imgui.SelectableBoolV(opt.label, sel, 0, imgui.NewVec2(0, 0)) {
				a.audioIdx = int32(i)
			}
		}
		imgui.EndCombo()
	}

	imgui.SetNextItemWidth(-1)
	if imgui.BeginCombo("Resolucao", resOptions[a.resIdx].label) {
		for i, opt := range resOptions {
			sel := int32(i) == a.resIdx
			if imgui.SelectableBoolV(opt.label, sel, 0, imgui.NewVec2(0, 0)) {
				a.resIdx = int32(i)
			}
		}
		imgui.EndCombo()
	}

	hwMode := ffmpeg.HWSoftware
	if a.useHW {
		hwMode = ffmpeg.HWAuto
	}
	encName, _, isHW := ffmpeg.ResolveEncoder(a.caps, a.codec, hwMode)
	modeLabel := "CPU"
	if isHW {
		modeLabel = "GPU (" + a.caps.Codecs[a.codec].HWLabel + ")"
	} else if a.lockMode == "size" && (encName == "libx264" || encName == "libx265") {
		modeLabel = "CPU 2-Pass"
	}
	imgui.TextDisabled(fmt.Sprintf("Encoder: %s (%s)", encName, modeLabel))

	imgui.Dummy(imgui.NewVec2(0, 6))
	a.pushAccentButton()
	if imgui.ButtonV("Exportar Video", imgui.NewVec2(-1, 40)) {
		a.startExportFlow()
	}
	a.popAccentButton()

	imgui.EndChild()
	imgui.EndChild()
}

func (a *App) renderTimeline() {
	availW := imgui.ContentRegionAvail().X
	trackH := float32(44)
	pos := imgui.CursorScreenPos()

	// Interactive invisible button covering the entire timeline track
	imgui.InvisibleButton("##TimelineTrack", imgui.NewVec2(availW, trackH))
	isHovered := imgui.IsItemHovered()
	isActive := imgui.IsItemActive()
	mouseX := imgui.MousePos().X

	dur := a.duration
	if dur <= 0 {
		dur = 1
	}

	startX := pos.X + float32(a.trimStart/dur)*availW
	endX := pos.X + float32(a.trimEnd/dur)*availW
	playX := pos.X + float32(math.Min(1, math.Max(0, a.currentTime/dur)))*availW
	handleW := float32(12)

	// Start dragging
	if isHovered && imgui.IsMouseClickedBool(0) {
		if math.Abs(float64(mouseX-startX)) <= float64(handleW+6) {
			a.dragging = dragStart
		} else if math.Abs(float64(mouseX-endX)) <= float64(handleW+6) {
			a.dragging = dragEnd
		} else {
			a.dragging = dragSeek
		}
	}

	if a.dragging != dragNone && (isActive || imgui.IsMouseDown(0)) {
		ratio := float64(mouseX-pos.X) / float64(availW)
		if ratio < 0 {
			ratio = 0
		}
		if ratio > 1 {
			ratio = 1
		}
		t := ratio * dur
		minGap := math.Min(0.2, dur*0.01)

		switch a.dragging {
		case dragStart:
			a.trimStart = math.Max(0, math.Min(t, a.trimEnd-minGap))
			a.currentTime = a.trimStart
			if a.player != nil {
				a.player.Seek(a.trimStart)
			}
		case dragEnd:
			a.trimEnd = math.Min(dur, math.Max(t, a.trimStart+minGap))
			a.currentTime = a.trimEnd
			if a.player != nil {
				a.player.Seek(a.trimEnd)
			}
		case dragSeek:
			a.currentTime = t
			if a.player != nil {
				a.player.Seek(t)
			}
		}
		startX = pos.X + float32(a.trimStart/dur)*availW
		endX = pos.X + float32(a.trimEnd/dur)*availW
		playX = pos.X + float32(math.Min(1, math.Max(0, a.currentTime/dur)))*availW
	} else {
		a.dragging = dragNone
	}

	dl := imgui.WindowDrawList()
	colBg := colU32(0.05, 0.06, 0.09, 1.0)
	colDim := colU32(0.02, 0.02, 0.04, 0.72)
	colSelFill := colU32(0.36, 0.55, 1.0, 0.16)
	colAccent := colU32(0.36, 0.55, 1.0, 1.0)
	colAccentHi := colU32(0.50, 0.68, 1.0, 1.0)
	colTick := colU32(0.30, 0.35, 0.46, 0.55)
	colWhite := colU32(1.0, 1.0, 1.0, 0.95)

	// Track background
	dl.AddRectFilled(pos, imgui.NewVec2(pos.X+availW, pos.Y+trackH), colBg)

	// Ruler tick marks
	ticks := 20
	for i := 1; i < ticks; i++ {
		tx := pos.X + (availW/float32(ticks))*float32(i)
		h := float32(8)
		if i%5 == 0 {
			h = 15
		}
		dl.AddLine(imgui.NewVec2(tx, pos.Y+trackH-h), imgui.NewVec2(tx, pos.Y+trackH), colTick)
	}

	// Dimmed excluded regions
	dl.AddRectFilled(pos, imgui.NewVec2(startX, pos.Y+trackH), colDim)
	dl.AddRectFilled(imgui.NewVec2(endX, pos.Y), imgui.NewVec2(pos.X+availW, pos.Y+trackH), colDim)

	// Active trim selection band
	dl.AddRectFilled(imgui.NewVec2(startX, pos.Y), imgui.NewVec2(endX, pos.Y+trackH), colSelFill)
	dl.AddRectFilled(imgui.NewVec2(startX, pos.Y), imgui.NewVec2(endX, pos.Y+3), colAccent)
	dl.AddRectFilled(imgui.NewVec2(startX, pos.Y+trackH-3), imgui.NewVec2(endX, pos.Y+trackH), colAccent)

	// Start Handle Bar
	cStart := colAccent
	if a.dragging == dragStart {
		cStart = colAccentHi
	}
	dl.AddRectFilled(imgui.NewVec2(startX-handleW, pos.Y-2), imgui.NewVec2(startX, pos.Y+trackH+2), cStart)
	dl.AddLine(imgui.NewVec2(startX-handleW*0.5, pos.Y+12), imgui.NewVec2(startX-handleW*0.5, pos.Y+trackH-12), colWhite)

	// End Handle Bar
	cEnd := colAccent
	if a.dragging == dragEnd {
		cEnd = colAccentHi
	}
	dl.AddRectFilled(imgui.NewVec2(endX, pos.Y-2), imgui.NewVec2(endX+handleW, pos.Y+trackH+2), cEnd)
	dl.AddLine(imgui.NewVec2(endX+handleW*0.5, pos.Y+12), imgui.NewVec2(endX+handleW*0.5, pos.Y+trackH-12), colWhite)

	// Playhead line
	dl.AddLine(imgui.NewVec2(playX, pos.Y-3), imgui.NewVec2(playX, pos.Y+trackH+3), colWhite)

	// Trim range labels below timeline
	imgui.TextDisabled(fmt.Sprintf("Inicio: %s   |   Fim: %s   (Arraste as barras azuis para ajustar o corte)",
		formatTime(a.trimStart), formatTime(a.trimEnd)))
}

func (a *App) renderExportModal() {
	imgui.OpenPopupStr("Exportacao##Modal")
	vp := imgui.MainViewport()
	imgui.SetNextWindowPosV(
		imgui.NewVec2(vp.Pos().X+vp.Size().X*0.5, vp.Pos().Y+vp.Size().Y*0.5),
		imgui.CondAlways,
		imgui.NewVec2(0.5, 0.5),
	)
	imgui.SetNextWindowSize(imgui.NewVec2(460, 195))

	if imgui.BeginPopupModalV("Exportacao##Modal", nil, imgui.WindowFlagsNoResize|imgui.WindowFlagsNoMove) {
		a.mu.Lock()
		exporting := a.exporting
		prog := a.exportProgress
		done := a.exportDone
		errMsg := a.exportErr
		a.mu.Unlock()

		if exporting {
			imgui.TextUnformatted(fmt.Sprintf("%s  (Encoder: %s)", prog.Stage, prog.Encoder))
			imgui.Dummy(imgui.NewVec2(0, 8))
			imgui.ProgressBarV(float32(prog.Percent/100.0), imgui.NewVec2(-1, 22), fmt.Sprintf("%.1f%%", prog.Percent))
			if prog.Speed != "" {
				imgui.TextDisabled("Velocidade: " + prog.Speed)
			}
			imgui.Dummy(imgui.NewVec2(0, 14))
			if imgui.ButtonV("Cancelar", imgui.NewVec2(120, 32)) {
				a.cancelExport()
			}
		} else if done != nil {
			imgui.PushStyleColorVec4(imgui.ColText, imgui.NewVec4(0.20, 0.83, 0.60, 1.0))
			imgui.TextUnformatted("Exportacao Concluida!")
			imgui.PopStyleColor()
			imgui.Dummy(imgui.NewVec2(0, 6))
			imgui.TextUnformatted(fmt.Sprintf("Tamanho final: %.2f MB  |  Tempo: %.1fs  |  Encoder: %s",
				done.OutputSizeMB, done.ElapsedSec, done.EncoderUsed))
			imgui.TextDisabled(done.OutputPath)
			imgui.Dummy(imgui.NewVec2(0, 14))
			a.pushAccentButton()
			if imgui.ButtonV("Abrir Pasta", imgui.NewVec2(130, 32)) {
				openInFileManager(done.OutputPath)
			}
			a.popAccentButton()
			imgui.SameLine()
			if imgui.ButtonV("Fechar", imgui.NewVec2(100, 32)) {
				a.exportModal = false
				imgui.CloseCurrentPopup()
			}
		} else if errMsg != "" {
			imgui.PushStyleColorVec4(imgui.ColText, imgui.NewVec4(0.97, 0.44, 0.44, 1.0))
			imgui.TextUnformatted("Exportacao Interrompida")
			imgui.PopStyleColor()
			imgui.TextWrapped(errMsg)
			imgui.Dummy(imgui.NewVec2(0, 14))
			if imgui.ButtonV("Fechar", imgui.NewVec2(100, 32)) {
				a.exportModal = false
				imgui.CloseCurrentPopup()
			}
		}
		imgui.EndPopup()
	}
}

func (a *App) handleHotkeys() {
	if imgui.CurrentIO().WantTextInput() || a.exportModal {
		return
	}
	if imgui.IsKeyPressedBool(imgui.KeySpace) {
		a.togglePlay()
	} else if imgui.IsKeyPressedBool(imgui.KeyLeftBracket) {
		if a.currentTime < a.trimEnd-0.1 {
			a.trimStart = a.currentTime
		}
	} else if imgui.IsKeyPressedBool(imgui.KeyRightBracket) {
		if a.currentTime > a.trimStart+0.1 {
			a.trimEnd = a.currentTime
		}
	} else if imgui.IsKeyPressedBool(imgui.KeyLeftArrow) && a.player != nil {
		a.player.Seek(math.Max(0, a.currentTime-1))
	} else if imgui.IsKeyPressedBool(imgui.KeyRightArrow) && a.player != nil {
		a.player.Seek(math.Min(a.duration, a.currentTime+1))
	}
}

func (a *App) togglePlay() {
	if a.player == nil {
		return
	}
	if a.player.IsPaused() {
		if a.currentTime < a.trimStart || a.currentTime >= a.trimEnd {
			a.player.Seek(a.trimStart)
		}
		a.player.SetPaused(false)
	} else {
		a.player.SetPaused(true)
	}
}

func (a *App) openFileDialog() {
	path, err := zenity.SelectFile(
		zenity.Title("Selecionar Video"),
		zenity.FileFilters{
			{
				Name:     "Videos (*.mp4, *.mkv, *.mov, *.webm, *.avi, *.m4v, *.ts, *.flv)",
				Patterns: []string{"*.mp4", "*.mkv", "*.mov", "*.webm", "*.avi", "*.m4v", "*.ts", "*.flv", "*.wmv"},
			},
		},
	)
	if err != nil || path == "" {
		return
	}
	a.loadVideo(path)
}

func (a *App) loadVideo(path string) {
	if a.binsErr != nil {
		a.statusToast = "FFmpeg nao encontrado: " + a.binsErr.Error()
		return
	}
	info, err := ffmpeg.ProbeVideo(context.Background(), a.bins, path)
	if err != nil {
		a.statusToast = "Erro ao abrir video: " + err.Error()
		return
	}

	a.videoInfo = info
	a.duration = info.Duration
	a.trimStart = 0
	a.trimEnd = info.Duration
	a.currentTime = 0
	a.hasVideo = true
	a.statusToast = ""

	if !info.HasAudio {
		a.audioIdx = 4 // Mute
	} else if a.audioIdx == 4 {
		a.audioIdx = 1 // 128k
	}
	if info.BitrateKbps > 200 {
		br := info.BitrateKbps
		if br > 25000 {
			br = 25000
		}
		a.lockedBitrate = int32((br / 100) * 100)
	}

	if a.player != nil {
		_ = a.player.LoadFile(path)
	}
}

func (a *App) startExportFlow() {
	if !a.hasVideo || a.binsErr != nil {
		return
	}

	dir := filepath.Dir(a.videoInfo.Path)
	base := strings.TrimSuffix(filepath.Base(a.videoInfo.Path), filepath.Ext(a.videoInfo.Path))
	defaultPath := filepath.Join(dir, fmt.Sprintf("%s_trimmed_%s.mp4", base, a.codec))

	outPath, err := zenity.SelectFileSave(
		zenity.Title("Salvar Video Exportado"),
		zenity.Filename(defaultPath),
		zenity.ConfirmOverwrite(),
		zenity.FileFilters{
			{Name: "MP4 Video (*.mp4)", Patterns: []string{"*.mp4"}},
			{Name: "Matroska Video (*.mkv)", Patterns: []string{"*.mkv"}},
		},
	)
	if err != nil || outPath == "" {
		return
	}

	if a.player != nil {
		a.player.SetPaused(true)
	}

	hwMode := ffmpeg.HWSoftware
	if a.useHW {
		hwMode = ffmpeg.HWAuto
	}

	req := ffmpeg.ExportRequest{
		InputPath:        a.videoInfo.Path,
		OutputPath:       outPath,
		StartSec:         a.trimStart,
		EndSec:           a.trimEnd,
		Codec:            a.codec,
		HWAccel:          hwMode,
		LockMode:         a.lockMode,
		TargetSizeMB:     a.targetSizeMB,
		VideoBitrateKbps: int(a.lockedBitrate),
		AudioBitrateKbps: a.effectiveAudioKbps(),
		MaxHeight:        resOptions[a.resIdx].height,
		HasAudio:         a.videoInfo.HasAudio,
	}

	ctx, cancel := context.WithCancel(context.Background())
	a.mu.Lock()
	a.exporting = true
	a.exportModal = true
	a.exportCancel = cancel
	a.exportDone = nil
	a.exportErr = ""
	a.exportProgress = ffmpeg.ProgressUpdate{Stage: "Iniciando FFmpeg..."}
	a.mu.Unlock()

	go func() {
		res, err := ffmpeg.Export(ctx, a.bins, a.caps, req, func(p ffmpeg.ProgressUpdate) {
			a.mu.Lock()
			a.exportProgress = p
			a.mu.Unlock()
		})
		a.mu.Lock()
		a.exporting = false
		a.exportCancel = nil
		if err != nil {
			a.exportErr = err.Error()
		} else {
			a.exportDone = &res
		}
		a.mu.Unlock()
	}()
}

func (a *App) cancelExport() {
	a.mu.Lock()
	cancel := a.exportCancel
	a.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (a *App) effectiveAudioKbps() int {
	if a.hasVideo && !a.videoInfo.HasAudio {
		return 0
	}
	return audioOptions[a.audioIdx].kbps
}

func (a *App) codecButton(c ffmpeg.Codec, name string) {
	cs := a.caps.Codecs[c]
	tag := "CPU"
	if cs.HWVerified && cs.HWLabel != "" {
		tag = cs.HWLabel
	}
	label := fmt.Sprintf("%s [%s]", name, tag)
	active := a.codec == c
	if active {
		a.pushAccentButton()
	}
	if imgui.Button(label) {
		a.codec = c
	}
	if active {
		a.popAccentButton()
	}
}

func (a *App) modeButton(label string, active bool) bool {
	if active {
		a.pushAccentButton()
	}
	clicked := imgui.Button(label)
	if active {
		a.popAccentButton()
	}
	return clicked
}

func (a *App) pushAccentButton() {
	imgui.PushStyleColorVec4(imgui.ColButton, imgui.NewVec4(0.36, 0.55, 1.0, 1.0))
	imgui.PushStyleColorVec4(imgui.ColButtonHovered, imgui.NewVec4(0.44, 0.62, 1.0, 1.0))
	imgui.PushStyleColorVec4(imgui.ColButtonActive, imgui.NewVec4(0.28, 0.47, 0.94, 1.0))
}

func (a *App) popAccentButton() {
	imgui.PopStyleColorV(3)
}

func (a *App) systemStatusText() string {
	if a.binsErr != nil {
		return "Erro FFmpeg: " + a.binsErr.Error()
	}
	if a.playerErr != nil {
		return "Aviso libmpv: " + a.playerErr.Error()
	}
	hw := []string{}
	for _, c := range []ffmpeg.Codec{ffmpeg.CodecH264, ffmpeg.CodecH265, ffmpeg.CodecAV1} {
		if cs := a.caps.Codecs[c]; cs.HWVerified && cs.HWLabel != "" {
			hw = append(hw, fmt.Sprintf("%s:%s", strings.ToUpper(string(c)), cs.HWLabel))
		}
	}
	hwText := "CPU"
	if len(hw) > 0 {
		hwText = strings.Join(hw, ", ")
	}
	return fmt.Sprintf("FFmpeg (%s) + libmpv prontos  |  GPU: %s", a.caps.FFmpegSource, hwText)
}

func colU32(r, g, b, a float32) uint32 {
	return imgui.ColorConvertFloat4ToU32(imgui.NewVec4(r, g, b, a))
}

func formatTime(sec float64) string {
	if math.IsNaN(sec) || math.IsInf(sec, 0) || sec < 0 {
		sec = 0
	}
	hrs := int(sec) / 3600
	mins := (int(sec) % 3600) / 60
	rem := sec - float64(hrs*3600+mins*60)
	if hrs > 0 {
		return fmt.Sprintf("%02d:%02d:%04.1f", hrs, mins, rem)
	}
	return fmt.Sprintf("%02d:%04.1f", mins, rem)
}

func formatBitrate(kbps int) string {
	if kbps >= 1000 {
		return fmt.Sprintf("%.2f Mbps (%d kbps)", float64(kbps)/1000.0, kbps)
	}
	return fmt.Sprintf("%d kbps", kbps)
}

func openInFileManager(filePath string) {
	dir := filepath.Dir(filePath)
	switch runtime.GOOS {
	case "windows":
		_ = exec.Command("explorer", "/select,", filePath).Start()
	case "darwin":
		_ = exec.Command("open", "-R", filePath).Start()
	default:
		_ = exec.Command("xdg-open", dir).Start()
	}
}

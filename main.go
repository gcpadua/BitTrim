package main

import (
	"bytes"
	_ "embed"
	"image"
	_ "image/png"
	"log"
	"os"
	"runtime"

	"github.com/AllenDang/cimgui-go/backend"
	"github.com/AllenDang/cimgui-go/backend/glfwbackend"
	"github.com/AllenDang/cimgui-go/imgui"
	_ "github.com/AllenDang/cimgui-go/impl/glfw"
	"github.com/gcpadua/BitTrim/internal/ui"
)

//go:embed build/appicon.png
var appIconPNG []byte

func init() {
	runtime.LockOSThread()
}

func main() {
	app := ui.NewApp()
	defer app.Destroy()

	// Allow opening a video via CLI argument / "Open With"
	if len(os.Args) > 1 {
		app.QueueDroppedFile(os.Args[1])
	}

	b, err := backend.CreateBackend(glfwbackend.NewGLFWBackend())
	if err != nil {
		log.Fatalf("failed to create GLFW backend: %v", err)
	}

	b.SetAfterCreateContextHook(func() {
		app.ApplyTheme()
	})

	b.SetBgColor(imgui.NewVec4(0.06, 0.07, 0.09, 1.0))
	b.SetTargetFPS(144)
	b.CreateWindow("BitTrim", 1220, 820)

	if img, _, err := image.Decode(bytes.NewReader(appIconPNG)); err == nil {
		b.SetIcons(img)
	}

	b.SetDropCallback(func(paths []string) {
		if len(paths) > 0 {
			app.QueueDroppedFile(paths[0])
		}
	})

	b.Run(app.Render)
}

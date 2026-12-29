# BitTrim — Native Video Trimmer & Target-Size Compressor

**BitTrim** is a **100% native** (zero WebView / zero Electron) cross-platform desktop application for **Windows (`.exe`)** and **Linux (`.AppImage`)**, built with **Go + Dear ImGui (OpenGL/GLFW) + `libmpv` + FFmpeg**, designed to trim and re-encode videos in **H.264**, **H.265 (HEVC)**, or **AV1**.

## Features

- **100% Native GPU UI (OpenGL + Dear ImGui):** lightweight, fast, and completely WebView-free, bundled with open-source **Roboto** and **Font Awesome 6 Free Solid** icons.
- **Native `libmpv` Player (OpenGL FBO):** plays virtually any container/codec (MP4, MKV, MOV, WEBM, AVI, H.264, H.265, AV1, VP9) with synchronized audio, hardware decoding, and frame-by-frame stepping.
- **Drag & Drop Start Screen:** drop any video onto the window or select one via the native OS file picker.
- **Custom Dual-Handle Trim Timeline:** draggable Start and End bars, trim-region loop, and keyboard shortcuts (`Space`, `[`, `]`, `←`, `→`).
- **Codec Selector Above Player:** switch between **H.264**, **H.265**, and **AV1** with automatic hardware acceleration detection (**VAAPI** on Linux; **NVENC / QSV / AMF** on Windows) and CPU fallback (`libx264`, `libx265`, `libsvtav1`).
- **Dual Lock Modes:**
  - **Lock Size (Target File Size):** choose a preset (**Discord Free 10 MB**, **20 MB**, **50 MB**, **100 MB**, **Discord Nitro 500 MB**, or **Custom**) — adjusting clip duration automatically recalculates video bitrate (using 2-pass encoding for software H.264/H.265).
  - **Lock Bitrate:** choose any video bitrate up to the source video's original bitrate — adjusting clip duration dynamically updates the estimated output size.
- **Zero External Dependencies (Self-Contained Builds):**
  - **Linux `.AppImage`:** bundles `ffmpeg` + `ffprobe` (BtbN Linux64 GPL with verified **VAAPI** support) and `libmpv.so.2`.
  - **Windows `.exe`:** single self-contained GUI executable with `ffmpeg.exe`, `ffprobe.exe`, and `libmpv-2.dll` embedded internally (`-tags embed_ffmpeg`).

## Local Development

```bash
# Run Go backend, FFmpeg, and libmpv tests
go test -v ./internal/...

# Build natively (Linux requires gcc, libgl, xorg-dev, and libmpv)
go build -o BitTrim .
```

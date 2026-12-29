# BitTrim — Native Video Trimmer & Target-Size Compressor

**BitTrim** é uma aplicação desktop **100% nativa (zero WebView / zero Electron)** para **Windows (`.exe`)** e **Linux (`.AppImage`)**, escrita em **Go + Dear ImGui (OpenGL/GLFW) + `libmpv` + FFmpeg**, para cortar e recodificar vídeos em **H.264**, **H.265 (HEVC)** ou **AV1**.

## Recursos

- **Interface 100% nativa (OpenGL + Dear ImGui):** leve, rápida e sem WebView.
- **Player nativo via `libmpv` (OpenGL FBO):** reproduz praticamente qualquer container/codec (MP4, MKV, MOV, WEBM, AVI, H.264, H.265, AV1, VP9) com áudio sincronizado, decodificação por hardware e step frame-a-frame.
- **Tela inicial Arraste e Solte:** arraste qualquer vídeo para a janela (callback nativo GLFW) ou clique para selecionar via diálogo nativo do sistema.
- **Timeline de corte customizada:** duas barras arrastáveis (Início e Fim), loop no trecho cortado e atalhos (`Espaço`, `[`, `]`, `←`, `→`).
- **Seletor de Codec acima do player:** **H.264**, **H.265** ou **AV1**, com detecção automática de GPU (**VAAPI** no Linux; **NVENC / QSV / AMF** no Windows) e fallback para CPU (`libx264`, `libx265`, `libsvtav1`).
- **Dois modos de travamento:**
  - **Travar Tamanho (Target Size):** presets **Discord Free (10 MB)**, **20 MB**, **50 MB**, **100 MB**, **Discord Nitro (500 MB)** ou **Custom** — variar o corte recalcula automaticamente o bitrate de vídeo (com 2-pass em software).
  - **Travar Bitrate:** variar o corte atualiza em tempo real o tamanho final estimado.
- **Tudo embutido (zero dependências):**
  - **Linux `.AppImage`:** empacota `ffmpeg` + `ffprobe` (BtbN Linux64 GPL com suporte **VAAPI**) e `libmpv.so.2`.
  - **Windows `.exe`:** binário único com `ffmpeg.exe`, `ffprobe.exe` e `libmpv-2.dll` embutidos internamente (`-tags embed_ffmpeg`).

## Desenvolvimento Local

```bash
# Rodar testes do backend Go + FFmpeg + libmpv
go test -v ./internal/...

# Compilar nativamente (Linux requer gcc, libgl, xorg-dev e libmpv)
go build -o BitTrim .
```

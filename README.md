# BitTrim — Video Trimmer & Target-Size Compressor

**BitTrim** é uma aplicação desktop multiplataforma (**Windows `.exe`** e **Linux `.AppImage`**) escrita em **Go + Wails v2** para cortar e recodificar vídeos em **H.264**, **H.265 (HEVC)** ou **AV1**, atingindo um tamanho de arquivo alvo (Discord Free 10 MB, 20 MB, 50 MB, 100 MB, Discord Nitro 500 MB ou customizado) ou mantendo um bitrate fixo.

## Recursos

- **Tela inicial Arraste e Solte**: arraste qualquer vídeo para a janela ou clique para selecionar.
- **Player integrado com Timeline de Corte**: duas barras arrastáveis (Início e Fim), strip de thumbnails, loop no trecho cortado e atalhos (`Espaço`, `[`, `]`, `←`, `→`).
- **Seletor de Codec acima do player**: **H.264**, **H.265** ou **AV1**, com detecção automática de aceleração de hardware (**VAAPI** no Linux; **NVENC / QSV / AMF** no Windows) e fallback para CPU (`libx264`, `libx265`, `libsvtav1`).
- **Dois modos de travamento**:
  - **Travar Tamanho (Target Size)**: escolha um preset (**Discord Free 10 MB**, **20 MB**, **50 MB**, **100 MB**, **Discord Nitro 500 MB** ou **Custom**) — ao variar a duração do corte, o bitrate de vídeo é recalculado automaticamente (com 2-pass em software para precisão máxima).
  - **Travar Bitrate**: defina o bitrate de vídeo — ao variar a duração do corte, o tamanho final estimado é atualizado em tempo real.
- **FFmpeg embutido (zero dependências)**:
  - **Linux `.AppImage`**: empacota `ffmpeg` e `ffprobe` (BtbN Linux64 GPL) com suporte a **VAAPI** (`h264_vaapi`, `hevc_vaapi`, `av1_vaapi`).
  - **Windows `.exe`**: binário único com `ffmpeg.exe` e `ffprobe.exe` embutidos internamente (`-tags embed_ffmpeg`).

## Desenvolvimento Local

```bash
# Rodar testes do backend Go + FFmpeg
go test -v ./internal/...

# Compilar localmente (requer Wails CLI v2 e webkit2gtk-4.1 no Linux)
wails build -tags webkit2_41
```

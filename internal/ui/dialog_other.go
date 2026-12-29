//go:build !linux

package ui

import (
	"errors"
	"os/exec"
	"path/filepath"
	"runtime"

	"github.com/ncruces/zenity"
)

func pickVideoFile() (string, error) {
	path, err := zenity.SelectFile(
		zenity.Title("Selecionar Video"),
		zenity.FileFilters{
			{
				Name:     "Videos (*.mp4, *.mkv, *.mov, *.webm, *.avi, *.m4v, *.ts, *.flv)",
				Patterns: []string{"*.mp4", "*.mkv", "*.mov", "*.webm", "*.avi", "*.m4v", "*.ts", "*.flv", "*.wmv"},
			},
		},
	)
	if errors.Is(err, zenity.ErrCanceled) {
		return "", nil
	}
	return path, err
}

func pickSaveFile(defaultPath string) (string, error) {
	path, err := zenity.SelectFileSave(
		zenity.Title("Salvar Video Exportado"),
		zenity.Filename(defaultPath),
		zenity.ConfirmOverwrite(),
		zenity.FileFilters{
			{Name: "MP4 Video (*.mp4)", Patterns: []string{"*.mp4"}},
			{Name: "Matroska Video (*.mkv)", Patterns: []string{"*.mkv"}},
		},
	)
	if errors.Is(err, zenity.ErrCanceled) {
		return "", nil
	}
	return path, err
}

func openInFileManager(filePath string) {
	switch runtime.GOOS {
	case "windows":
		_ = exec.Command("explorer", "/select,", filePath).Start()
	case "darwin":
		_ = exec.Command("open", "-R", filePath).Start()
	default:
		_ = exec.Command("xdg-open", filepath.Dir(filePath)).Start()
	}
}

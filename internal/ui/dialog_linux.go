//go:build linux

package ui

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// cleanHostEnv restores the host's original LD_LIBRARY_PATH when running inside
// an AppImage so native host utilities (kdialog, zenity, xdg-open) never crash
// trying to load bundled libraries from $APPDIR/usr/lib.
func cleanHostEnv() []string {
	orig, inAppImage := os.LookupEnv("BITTRIM_ORIG_LD_LIBRARY_PATH")
	if !inAppImage {
		return nil
	}
	env := make([]string, 0, len(os.Environ()))
	for _, kv := range os.Environ() {
		if strings.HasPrefix(kv, "LD_LIBRARY_PATH=") ||
			strings.HasPrefix(kv, "QT_PLUGIN_PATH=") ||
			strings.HasPrefix(kv, "QML2_IMPORT_PATH=") {
			continue
		}
		env = append(env, kv)
	}
	if orig != "" {
		env = append(env, "LD_LIBRARY_PATH="+orig)
	}
	return env
}

func isKDE() bool {
	desk := strings.ToUpper(os.Getenv("XDG_CURRENT_DESKTOP"))
	return strings.Contains(desk, "KDE") || os.Getenv("KDE_FULL_SESSION") != ""
}

func pickVideoFile() (string, error) {
	home, _ := os.UserHomeDir()
	kdialogArgs := []string{
		"--title", "Selecionar Video",
		"--getopenfilename", home,
		"Videos (*.mp4 *.mkv *.mov *.webm *.avi *.m4v *.ts *.flv *.wmv);;Todos os arquivos (*)",
	}
	zenityArgs := []string{
		"--file-selection",
		"--title=Selecionar Video",
		"--file-filter=Videos | *.mp4 *.mkv *.mov *.webm *.avi *.m4v *.ts *.flv *.wmv *.MP4 *.MKV *.MOV *.WEBM",
		"--file-filter=Todos os arquivos | *",
	}

	type tool struct {
		bin  string
		args []string
	}
	order := []tool{
		{"zenity", zenityArgs},
		{"kdialog", kdialogArgs},
	}
	if isKDE() {
		order = []tool{
			{"kdialog", kdialogArgs},
			{"zenity", zenityArgs},
		}
	}

	var lastErr error
	foundAny := false
	for _, t := range order {
		binPath, err := exec.LookPath(t.bin)
		if err != nil {
			continue
		}
		foundAny = true
		cmd := exec.Command(binPath, t.args...)
		if env := cleanHostEnv(); env != nil {
			cmd.Env = env
		}
		out, err := cmd.Output()
		if err != nil {
			if exitErr, ok := err.(*exec.ExitError); ok && exitErr.ExitCode() == 1 {
				return "", nil // User cancelled cleanly
			}
			lastErr = fmt.Errorf("%s: %w", t.bin, err)
			continue
		}
		return strings.TrimSpace(string(out)), nil
	}

	if !foundAny {
		return "", fmt.Errorf("nenhum seletor de arquivos (kdialog/zenity) encontrado no sistema")
	}
	return "", lastErr
}

func pickSaveFile(defaultPath string) (string, error) {
	kdialogArgs := []string{
		"--title", "Salvar Video Exportado",
		"--getsavefilename", defaultPath,
		"MP4 Video (*.mp4);;Matroska Video (*.mkv)",
	}
	zenityArgs := []string{
		"--file-selection",
		"--save",
		"--confirm-overwrite",
		"--title=Salvar Video Exportado",
		"--filename=" + defaultPath,
		"--file-filter=MP4 Video (*.mp4) | *.mp4",
		"--file-filter=Matroska Video (*.mkv) | *.mkv",
	}

	type tool struct {
		bin  string
		args []string
	}
	order := []tool{
		{"zenity", zenityArgs},
		{"kdialog", kdialogArgs},
	}
	if isKDE() {
		order = []tool{
			{"kdialog", kdialogArgs},
			{"zenity", zenityArgs},
		}
	}

	var lastErr error
	foundAny := false
	for _, t := range order {
		binPath, err := exec.LookPath(t.bin)
		if err != nil {
			continue
		}
		foundAny = true
		cmd := exec.Command(binPath, t.args...)
		if env := cleanHostEnv(); env != nil {
			cmd.Env = env
		}
		out, err := cmd.Output()
		if err != nil {
			if exitErr, ok := err.(*exec.ExitError); ok && exitErr.ExitCode() == 1 {
				return "", nil // User cancelled
			}
			lastErr = fmt.Errorf("%s: %w", t.bin, err)
			continue
		}
		p := strings.TrimSpace(string(out))
		if p != "" && filepath.Ext(p) == "" {
			p += ".mp4"
		}
		return p, nil
	}

	if !foundAny {
		return "", fmt.Errorf("nenhum seletor de arquivos (kdialog/zenity) encontrado no sistema")
	}
	return "", lastErr
}

func openInFileManager(filePath string) {
	dir := filepath.Dir(filePath)
	cmd := exec.Command("xdg-open", dir)
	if env := cleanHostEnv(); env != nil {
		cmd.Env = env
	}
	_ = cmd.Start()
}

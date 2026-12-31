package main

import (
	"os/exec"
	"path/filepath"
	"runtime"

	"github.com/rexchoppers/trellis/internal/config"
	"github.com/rexchoppers/trellis/internal/setup"
	"github.com/wailsapp/wails/v3/pkg/application"
)

func (a *App) ChooseFolder() (string, error) {
	return application.Get().Dialog.OpenFile().
		CanChooseDirectories(true).
		CanChooseFiles(false).
		SetTitle("Choose the project folder").
		PromptForSingleSelection()
}

func (a *App) SaveProject(input setup.ProjectInput) (setup.ProjectStatus, error) {
	return a.setup.SaveProject(input)
}

func (a *App) Projects() ([]setup.ProjectStatus, error) {
	return a.setup.Projects()
}

func (a *App) Defaults() (config.ModelChoice, error) {
	return a.setup.Defaults()
}

func (a *App) SaveDefaults(choice config.ModelChoice) error {
	return a.setup.SaveDefaults(choice)
}

func (a *App) ForgetProject(path string) error {
	return a.setup.ForgetProject(path)
}

func (a *App) ShowInFinder(path string) error {
	if runtime.GOOS == "windows" {
		return exec.Command("explorer", filepath.Clean(path)).Start()
	}
	return exec.Command("open", path).Start()
}

//go:build !server

package services

import "github.com/wailsapp/wails/v3/pkg/application"

// pickDirectory opens the native folder picker.
func pickDirectory(title string) (string, error) {
	app := application.Get()
	if app == nil {
		return "", errDialogUnavailable
	}
	return app.Dialog.OpenFile().
		CanChooseFiles(false).
		CanChooseDirectories(true).
		CanCreateDirectories(true).
		SetTitle(title).
		PromptForSingleSelection()
}

// pickFile opens the native file picker for a single file.
func pickFile(title string, filters ...fileFilter) (string, error) {
	app := application.Get()
	if app == nil {
		return "", errDialogUnavailable
	}
	d := app.Dialog.OpenFile().
		CanChooseFiles(true).
		CanChooseDirectories(false).
		SetTitle(title)
	for _, f := range filters {
		d = d.AddFilter(f.Label, f.Pattern)
	}
	return d.PromptForSingleSelection()
}

// pickFiles opens the native file picker for one or more files.
func pickFiles(title string, filters ...fileFilter) ([]string, error) {
	app := application.Get()
	if app == nil {
		return nil, errDialogUnavailable
	}
	d := app.Dialog.OpenFile().
		CanChooseFiles(true).
		CanChooseDirectories(false).
		SetTitle(title)
	for _, f := range filters {
		d = d.AddFilter(f.Label, f.Pattern)
	}
	return d.PromptForMultipleSelection()
}

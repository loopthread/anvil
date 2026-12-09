//go:build server

package services

// The headless build has no native dialogs. The web frontend uses its own
// server-side path picker instead of these methods.

func pickDirectory(string) (string, error) { return "", errDialogUnavailable }

func pickFile(string, ...fileFilter) (string, error) { return "", errDialogUnavailable }

func pickFiles(string, ...fileFilter) ([]string, error) { return nil, errDialogUnavailable }

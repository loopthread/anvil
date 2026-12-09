package services

import "errors"

// fileFilter describes one file type offered by a native picker.
type fileFilter struct {
	Label   string
	Pattern string
}

// errDialogUnavailable is returned when a native picker is requested from a
// build that has no desktop GUI (the headless/web build).
var errDialogUnavailable = errors.New("native file picker is not available in the web UI")

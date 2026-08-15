package run

import (
	"os"
	"time"
)

// NewWorkdir creates a unique per-run working directory.
//
// If baseDir is empty, it creates a system temp directory and returns a cleanup
// function that removes it.
//
// If baseDir is provided, it ensures baseDir exists, creates a unique subdir
// inside it, and returns a no-op cleanup function.
func NewWorkdir(baseDir, prefix string) (runDir string, cleanup func(), err error) {
	pattern := "subtitle-tools-" + prefix + "-" + time.Now().Format("20060102150405") + "-"
	if baseDir == "" {
		d, err := os.MkdirTemp("", pattern)
		if err != nil {
			return "", nil, err
		}
		return d, func() { _ = os.RemoveAll(d) }, nil
	}
	// ensure base exists
	if err := os.MkdirAll(baseDir, 0o755); err != nil {
		return "", nil, err
	}
	d, err := os.MkdirTemp(baseDir, pattern)
	if err != nil {
		return "", nil, err
	}
	return d, func() {}, nil
}

package syncbuf

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func NewDir() (*Dir, error) {
	wd, err := os.Getwd()
	if err != nil {
		return nil, fmt.Errorf("getting working dir: %w", err)
	}
	wd, err = os.MkdirTemp(wd, "endpointelf-syncbuf-dir-*")
	if err != nil {
		return nil, fmt.Errorf("creating temp dir: %w", err)
	}
	return &Dir{Dir: wd}, nil
}

type Dir struct {
	Dir string
}

func (d *Dir) Write(filename, content string) error {
	if d == nil {
		return nil
	}

	// Reduce filename from subdirs to a filename
	filename = strings.ReplaceAll(filename, "/", "_")
	filename = strings.ReplaceAll(filename, `\`, "_")
	filename = strings.ReplaceAll(filename, ".go", "_go")

	where := filepath.Join(d.Dir, filename)
	err := os.WriteFile(where, []byte(content), 0600)
	if err != nil {
		return fmt.Errorf("writing %s failed: %w", where, err)
	}
	return nil
}

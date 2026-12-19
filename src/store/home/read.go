package home

import (
	"fmt"
	"io"
	"os"
	"syscall"
)

// OpenFile opens a size-checked regular file without following symlinks.
func OpenFile(name string, limit int64) (*os.File, error) {
	f, err := os.OpenFile(name, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	info, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, err
	}
	if !info.Mode().IsRegular() {
		f.Close()
		return nil, fmt.Errorf("expected a regular file")
	}
	if info.Size() > limit {
		f.Close()
		return nil, fmt.Errorf("file exceeds %d bytes", limit)
	}
	return f, nil
}

// ReadFile bounds optional operator inputs and refuses symlinks and special files.
func ReadFile(name string, limit int64) ([]byte, error) {
	f, err := OpenFile(name, limit)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("file exceeds %d bytes", limit)
	}
	return data, err
}

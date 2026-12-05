package daemon

import (
	"compress/gzip"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
)

const (
	maxLogSize    = 10 * 1024 * 1024
	maxLogBackups = 4
)

type RotatingWriter struct {
	mu   sync.Mutex
	path string
	file *os.File
	size int64
}

func NewRotatingWriter(path string) (*RotatingWriter, error) {
	writer := &RotatingWriter{path: path}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	if err := writer.open(); err != nil {
		return nil, err
	}
	return writer, nil
}

func (w *RotatingWriter) open() error {
	file, err := os.OpenFile(w.path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return err
	}
	info, err := file.Stat()
	if err != nil {
		_ = file.Close()
		return err
	}
	w.file, w.size = file, info.Size()
	return nil
}

func (w *RotatingWriter) Write(data []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	var rotateErr error
	if w.size+int64(len(data)) > maxLogSize {
		rotateErr = w.rotate()
	}
	if w.file == nil {
		return 0, os.ErrClosed
	}
	n, err := w.file.Write(data)
	w.size += int64(n)
	if err != nil {
		return n, err
	}
	return n, rotateErr
}

func (w *RotatingWriter) Close() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.file == nil {
		return nil
	}
	err := w.file.Close()
	w.file = nil
	return err
}

func (w *RotatingWriter) rotate() error {
	if w.file != nil {
		_ = w.file.Close()
		w.file = nil
	}
	archiveErr := archiveLog(w.path)
	openErr := w.open()
	if archiveErr != nil {
		return archiveErr
	}
	return openErr
}

func archiveLog(path string) error {
	oldest := archivePath(path, maxLogBackups)
	if err := os.Remove(oldest); err != nil && !os.IsNotExist(err) {
		return err
	}
	for index := maxLogBackups - 1; index >= 1; index-- {
		if err := os.Rename(archivePath(path, index), archivePath(path, index+1)); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	if err := compressFile(path, path+".rotating"); err != nil {
		_ = os.Remove(path + ".rotating")
		return err
	}
	if err := os.Rename(path+".rotating", archivePath(path, 1)); err != nil {
		return err
	}
	return os.Remove(path)
}

func archivePath(path string, index int) string { return fmt.Sprintf("%s.%d.gz", path, index) }

func compressFile(source, destination string) error {
	input, err := os.Open(source)
	if err != nil {
		return err
	}
	defer input.Close()
	output, err := os.OpenFile(destination, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	compressed := gzip.NewWriter(output)
	_, copyErr := io.Copy(compressed, input)
	closeErr := compressed.Close()
	syncErr := output.Sync()
	outputCloseErr := output.Close()
	if copyErr != nil {
		return copyErr
	}
	if closeErr != nil {
		return closeErr
	}
	if syncErr != nil {
		return syncErr
	}
	return outputCloseErr
}

package config

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
)

const (
	defaultLogDir     = "logs"
	maxLogFileSize    = 10 * 1024 * 1024 // 10 MB
	maxLogBackupFiles = 5
)

type rotatingLogWriter struct {
	mu      sync.Mutex
	path    string
	file    *os.File
	size    int64
	maxSize int64
	backups int
}

func newRotatingLogWriter(path string, maxSize int64, backups int) (*rotatingLogWriter, error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0640)
	if err != nil {
		return nil, err
	}
	info, err := f.Stat()
	var size int64
	if err == nil {
		size = info.Size()
	}
	return &rotatingLogWriter{
		path:    path,
		file:    f,
		size:    size,
		maxSize: maxSize,
		backups: backups,
	}, nil
}

func (w *rotatingLogWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	if w.file == nil {
		if err := w.reopenLocked(); err != nil {
			return 0, err
		}
	}
	if w.size > 0 && w.size+int64(len(p)) > w.maxSize {
		if err := w.rotateLocked(); err != nil && w.file == nil {
			return 0, err
		}
	}
	n, err := w.file.Write(p)
	w.size += int64(n)
	return n, err
}

func (w *rotatingLogWriter) rotateLocked() error {
	for i := w.backups - 1; i >= 1; i-- {
		src := fmt.Sprintf("%s.%d", w.path, i)
		dst := fmt.Sprintf("%s.%d", w.path, i+1)
		if _, err := os.Stat(src); err == nil {
			if err := replaceLogFile(src, dst); err != nil {
				return err
			}
		} else if !os.IsNotExist(err) {
			return err
		}
	}
	closeErr := w.file.Close()
	w.file = nil
	if closeErr != nil {
		return errors.Join(closeErr, w.reopenLocked())
	}
	dst1 := fmt.Sprintf("%s.1", w.path)
	if err := replaceLogFile(w.path, dst1); err != nil && !os.IsNotExist(err) {
		return errors.Join(err, w.reopenLocked())
	}
	if err := w.reopenLocked(); err != nil {
		rollbackErr := os.Rename(dst1, w.path)
		return errors.Join(err, rollbackErr, w.reopenLocked())
	}
	return nil
}

func replaceLogFile(src, dst string) error {
	if info, err := os.Lstat(dst); err == nil {
		if !info.Mode().IsRegular() {
			return fmt.Errorf("tujuan rotasi bukan file biasa: %s", dst)
		}
		if err := os.Remove(dst); err != nil {
			return err
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	return os.Rename(src, dst)
}

func (w *rotatingLogWriter) reopenLocked() error {
	f, err := os.OpenFile(w.path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0640)
	if err != nil {
		return err
	}
	w.file = f
	w.size = 0
	if info, err := f.Stat(); err == nil {
		w.size = info.Size()
	}
	return nil
}

// InitLogging configures slog to write JSON logs to both stdout and a
// size-rotated <logDir>/app.log (mode 0640, 10 MB x 5 backups).
func InitLogging(logDir string) error {
	if logDir == "" {
		logDir = defaultLogDir
	}

	if err := os.MkdirAll(logDir, 0750); err != nil {
		return err
	}

	logPath := filepath.Join(logDir, "app.log")
	fileWriter, err := newRotatingLogWriter(logPath, maxLogFileSize, maxLogBackupFiles)
	if err != nil {
		return err
	}

	writer := io.MultiWriter(os.Stdout, fileWriter)
	handler := slog.NewJSONHandler(writer, &slog.HandlerOptions{
		Level: slog.LevelInfo,
	})
	slog.SetDefault(slog.New(handler))

	return nil
}

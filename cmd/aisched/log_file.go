package main

import (
	"errors"
	"os"
	"sync"

	"github.com/spf13/cobra"
)

const logFileLimit = 1 << 20

type logFileFlag struct {
	root *cobra.Command
	path string
}

func (f *logFileFlag) String() string { return f.path }
func (f *logFileFlag) Type() string   { return "string" }

// Set configura la salida durante el parseo para incluir la ayuda y los errores de argumentos.
func (f *logFileFlag) Set(path string) error {
	writer := &rotatingLog{path: path, limit: logFileLimit}
	file, err := writer.open()
	if err != nil {
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	f.path = path
	f.root.SetOut(writer)
	f.root.SetErr(writer)
	return nil
}

type rotatingLog struct {
	mu    sync.Mutex
	path  string
	limit int64
}

func (l *rotatingLog) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	written := 0
	for len(p) > 0 {
		// Una sola escritura también puede superar el límite, por ejemplo un informe JSON.
		chunk := p[:min(int64(len(p)), l.limit)]
		n, err := l.writeChunk(chunk)
		written += n
		if err != nil {
			return written, err
		}
		p = p[n:]
	}
	return written, nil
}

func (l *rotatingLog) writeChunk(p []byte) (int, error) {
	info, err := os.Stat(l.path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return 0, err
	}
	if info != nil && info.Size() > l.limit-int64(len(p)) {
		if err := os.Rename(l.path, l.path+".1"); err != nil {
			return 0, err
		}
	}
	file, err := l.open()
	if err != nil {
		return 0, err
	}
	n, err := file.Write(p)
	return n, errors.Join(err, file.Close())
}

func (l *rotatingLog) open() (*os.File, error) {
	return os.OpenFile(l.path, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0600)
}

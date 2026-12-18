package server

import (
	"compress/gzip"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Logger writes "[15:04:05 INFO]: message" lines to stdout and, when a directory is set,
// to <dir>/latest.log. Like Paper, the previous latest.log is archived as
// <date>-<n>.log.gz at startup and whenever the local date changes.
type Logger struct {
	mu     sync.Mutex
	out    io.Writer
	dir    string
	file   *os.File
	day    string
	now    func() time.Time
	closed bool // Close was called: latest.log is not opened again
}

// NewLogger logs to stdout and, if dir is not empty, to files in dir.
func NewLogger(dir string) (*Logger, error) {
	return newLogger(os.Stdout, dir, time.Now)
}

func newLogger(out io.Writer, dir string, now func() time.Time) (*Logger, error) {
	l := &Logger{out: out, dir: dir, now: now}
	if dir == "" {
		return l, nil
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	latest := filepath.Join(dir, "latest.log")
	if st, err := os.Stat(latest); err == nil {
		if err := l.archive(st.ModTime().Format("2006-01-02")); err != nil {
			return nil, err
		}
	}
	if err := l.open(true); err != nil {
		return nil, err
	}
	return l, nil
}

// open opens latest.log, emptying it when trunc is set.
func (l *Logger) open(trunc bool) error {
	flag := os.O_CREATE | os.O_WRONLY | os.O_APPEND
	if trunc {
		flag = os.O_CREATE | os.O_WRONLY | os.O_TRUNC
	}
	f, err := os.OpenFile(filepath.Join(l.dir, "latest.log"), flag, 0o644)
	if err != nil {
		return err
	}
	l.file = f
	l.day = l.now().Format("2006-01-02")
	return nil
}

// archive compresses latest.log into the first free <day>-<n>.log.gz and removes it.
func (l *Logger) archive(day string) error {
	latest := filepath.Join(l.dir, "latest.log")
	src, err := os.Open(latest)
	if err != nil {
		return err
	}
	defer src.Close()
	for n := 1; ; n++ {
		name := filepath.Join(l.dir, fmt.Sprintf("%s-%d.log.gz", day, n))
		dst, err := os.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
		if os.IsExist(err) {
			continue
		}
		if err != nil {
			return err
		}
		zw := gzip.NewWriter(dst)
		_, err = io.Copy(zw, src)
		if cerr := zw.Close(); err == nil {
			err = cerr
		}
		if cerr := dst.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			os.Remove(name)
			return err
		}
		return os.Remove(latest)
	}
}

func (l *Logger) write(level, msg string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	var b strings.Builder
	for _, line := range strings.Split(strings.TrimRight(msg, "\n"), "\n") {
		fmt.Fprintf(&b, "[%s %s]: %s\n", now.Format("15:04:05"), level, line)
	}
	io.WriteString(l.out, b.String())
	if l.file == nil {
		// opening latest.log failed at a change of day: try again, appending
		if l.dir == "" || l.closed || l.open(false) != nil {
			return
		}
	}
	if day := now.Format("2006-01-02"); day != l.day {
		l.file.Close()
		l.file = nil
		archived := true
		if err := l.archive(l.day); err != nil {
			// keep the old lines: latest.log is then appended to, not emptied
			archived = false
			fmt.Fprintf(l.out, "[%s WARN]: could not archive latest.log: %v\n", now.Format("15:04:05"), err)
		}
		if err := l.open(archived); err != nil {
			fmt.Fprintf(l.out, "[%s WARN]: could not open latest.log: %v\n", now.Format("15:04:05"), err)
			return
		}
	}
	io.WriteString(l.file, b.String())
}

// Infof logs at INFO level.
func (l *Logger) Infof(format string, args ...any) { l.write("INFO", fmt.Sprintf(format, args...)) }

// Warnf logs at WARN level.
func (l *Logger) Warnf(format string, args ...any) { l.write("WARN", fmt.Sprintf(format, args...)) }

// Close closes the log file.
func (l *Logger) Close() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.closed = true
	if l.file == nil {
		return nil
	}
	err := l.file.Close()
	l.file = nil
	return err
}

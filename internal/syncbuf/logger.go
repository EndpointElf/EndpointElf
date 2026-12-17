package syncbuf

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"sync"
)

var (
	LevelTrace = slog.Level(-5)
)

type Options struct {
	Level slog.Level
}

func New(w io.Writer, options *Options) Logger {
	opts := &slog.HandlerOptions{
		Level: slog.LevelInfo,
	}
	if options != nil {
		opts.Level = options.Level
	}
	return &logger{
		lg: slog.New(slog.NewTextHandler(w, opts)),
	}
}

func NewTestLogger() Logger {
	return New(os.Stdout, &Options{
		Level: LevelTrace,
	})
}

func NewSlogTrace() *slog.Logger {
	opts := &slog.HandlerOptions{
		Level: LevelTrace,
	}
	return slog.New(slog.NewTextHandler(os.Stdout, opts))
}

type Logger interface {
	Info(msg string, args ...any)
	Debug(msg string, args ...any)
	Trace(msg string, args ...any)
}

type logger struct {
	mu sync.Mutex
	lg *slog.Logger
}

func (l *logger) Info(msg string, args ...any) {
	if l == nil {
		return
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	l.lg.Info(fmt.Sprintf(msg, args...))
}

func (l *logger) Debug(msg string, args ...any) {
	if l == nil {
		return
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	l.lg.Debug(fmt.Sprintf(msg, args...))
}

func (l *logger) Trace(msg string, args ...any) {
	if l == nil {
		return
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	l.lg.Log(context.Background(), LevelTrace, msg, args...)
}

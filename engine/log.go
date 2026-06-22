package engine

import (
	"fmt"
	"log"
	"runtime"
	"strings"
	"sync"
	"time"
)

// Level represents a log severity level.
type Level int

const (
	LevelInfo Level = iota + 1
	LevelError
	LevelWarning
	LevelDebug
	LevelFatal
)

func (l Level) String() string {
	switch l {
	case LevelInfo:
		return "INFO"
	case LevelError:
		return "ERROR"
	case LevelWarning:
		return "WARN"
	case LevelDebug:
		return "DEBUG"
	case LevelFatal:
		return "FATAL"
	default:
		return "?"
	}
}

// LogRecord is a single log entry correlated to a trace via TraceID.
type LogRecord struct {
	Level   Level
	Message string
	TraceID uint64
	Time    time.Time
	Caller  string
}

// LogSink receives log records. The default is StdLogSink; production replaces it
// with a remote/DB adapter (the adapter lives outside engine to preserve layer boundaries).
type LogSink interface {
	Log(LogRecord)
}

// StdLogSink writes to the standard logger.
type StdLogSink struct{}

func (StdLogSink) Log(r LogRecord) {
	log.Printf("[%s][trace=%d] %s %s", r.Level, r.TraceID, r.Caller, r.Message)
}

// AsyncSink wraps another sink and buffers writes through a channel with N workers.
// Call Close() to drain before shutdown.
type AsyncSink struct {
	dst  LogSink
	in   chan LogRecord
	wg   sync.WaitGroup
	once sync.Once
}

func NewAsyncSink(dst LogSink, workers, buffer int) *AsyncSink {
	if workers <= 0 {
		workers = 1
	}
	if buffer < 0 {
		buffer = 0
	}
	a := &AsyncSink{dst: dst, in: make(chan LogRecord, buffer)}
	a.wg.Add(workers)
	for i := 0; i < workers; i++ {
		go func() {
			defer a.wg.Done()
			for r := range a.in {
				// Recover from sink panics so one bad record doesn't kill
				// the worker and silently drop every subsequent log.
				// Regression for IMPROVEMENTS #9.
				func() {
					defer func() {
						if rec := recover(); rec != nil {
							log.Printf("AsyncSink worker panic: %v record=%+v", rec, r)
						}
					}()
					a.dst.Log(r)
				}()
			}
		}()
	}
	return a
}

func (a *AsyncSink) Log(r LogRecord) {
	defer func() { _ = recover() }() // guard against send-after-close
	a.in <- r
}

// Close drains the channel and waits for all workers to finish.
func (a *AsyncSink) Close() {
	a.once.Do(func() {
		close(a.in)
		a.wg.Wait()
	})
}

// Logger is bound to a TraceID and pushes LogRecords to a sink. Obtained from Context.
type Logger struct {
	sink    LogSink
	traceID uint64
}

func NewLogger(sink LogSink, traceID uint64) *Logger {
	if sink == nil {
		sink = StdLogSink{}
	}
	return &Logger{sink: sink, traceID: traceID}
}

func (l *Logger) write(level Level, msg string) {
	l.sink.Log(LogRecord{
		Level:   level,
		Message: msg,
		TraceID: l.traceID,
		Time:    time.Now(),
		Caller:  caller(3), // write ← Info/Error/… ← caller
	})
}

func (l *Logger) Info(msg string)    { l.write(LevelInfo, msg) }
func (l *Logger) Error(msg string)   { l.write(LevelError, msg) }
func (l *Logger) Warning(msg string) { l.write(LevelWarning, msg) }
func (l *Logger) Debug(msg string)   { l.write(LevelDebug, msg) }
func (l *Logger) Fatal(msg string)   { l.write(LevelFatal, msg) }

// caller returns a compact "file:line" string, skipping the given number of internal frames.
func caller(skip int) string {
	_, file, line, ok := runtime.Caller(skip)
	if !ok {
		return "?:0"
	}
	if i := strings.LastIndex(file, "/"); i >= 0 {
		file = file[i+1:]
	}
	return fmt.Sprintf("%s:%d", file, line)
}

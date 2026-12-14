package perchline

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// logRecord is one structured log line written to <dataDir>/logs/<date>.jsonl.
type logRecord struct {
	Time  string `json:"time"`
	Level string `json:"level"`
	Msg   string `json:"msg"`
}

// fileLogger writes structured JSONL records to a daily file. Safe for
// concurrent use.
type fileLogger struct {
	mu   sync.Mutex
	file *os.File
}

// newFileLogger opens (creating) today's JSONL file directly under logDir.
func newFileLogger(logDir string) (*fileLogger, error) {
	if err := os.MkdirAll(logDir, 0o755); err != nil {
		return nil, err
	}
	path := filepath.Join(logDir, time.Now().UTC().Format("2006-01-02")+".jsonl")
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return nil, err
	}
	return &fileLogger{file: f}, nil
}

func (l *fileLogger) write(level, format string, args ...any) {
	rec := logRecord{
		Time:  time.Now().UTC().Format(time.RFC3339Nano),
		Level: level,
		Msg:   fmt.Sprintf(format, args...),
	}
	b, err := json.Marshal(rec)
	if err != nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	_, _ = l.file.Write(append(b, '\n'))
}

// Infof logs at info level.
func (l *fileLogger) Infof(format string, args ...any) { l.write("info", format, args...) }

// Errorf logs at error level.
func (l *fileLogger) Errorf(format string, args ...any) { l.write("error", format, args...) }

// Close flushes and closes the underlying file.
func (l *fileLogger) Close() error { return l.file.Close() }

// logf and logfErr are the process-wide logging sinks. logf carries info/
// debug messages; logfErr carries errors. They default to stderr so tests and
// `perchline run` need no files. SetLogLevel controls the minimum level emitted.
var (
	logf     func(format string, args ...any)
	logfErr  func(format string, args ...any)
	logLevel = "info" // "debug" | "info" | "error"
)

// levelPrio orders levels so a given logLevel admits everything at or above it.
var levelPrio = map[string]int{"debug": 0, "info": 1, "error": 2}

func shouldLog(level string) bool {
	return levelPrio[level] >= levelPrio[logLevel]
}

func init() {
	logf = func(format string, args ...any) {
		if shouldLog("info") {
			log.Printf("perchline: "+format, args...)
		}
	}
	logfErr = func(format string, args ...any) {
		if shouldLog("error") {
			log.Printf("perchline: "+format, args...)
		}
	}
}

// SetLogLevel sets the minimum level emitted by logf/logfErr.
func SetLogLevel(level string) {
	if _, ok := levelPrio[level]; ok {
		logLevel = level
	}
}

// installFileLogger routes logf/logfErr to structured JSONL files under
// dataDir. It returns the open file logger so the caller can close it on
// shutdown; it is a no-op (returns nil,nil) if the file cannot be opened.
func installFileLogger(dataDir string) (*fileLogger, error) {
	fl, err := newFileLogger(dataDir)
	if err != nil {
		return nil, err
	}
	logf = func(format string, args ...any) {
		if shouldLog("info") {
			fl.Infof(format, args...)
		}
	}
	logfErr = func(format string, args ...any) {
		if shouldLog("error") {
			fl.Errorf(format, args...)
		}
	}
	return fl, nil
}

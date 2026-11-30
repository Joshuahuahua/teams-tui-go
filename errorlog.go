package main

import (
	"os"
	"path/filepath"
	"time"
)

const errorLogName = "errors.log"

// ErrorLogPath returns ~/.cache/teams-tui-go/errors.log.
func ErrorLogPath() string {
	dir, err := GetCacheDir()
	if err != nil {
		return ""
	}
	return filepath.Join(dir, errorLogName)
}

// LogError appends a timestamped entry to the error log. Failures are ignored.
func LogError(context string, err error) {
	if err == nil {
		return
	}
	path := ErrorLogPath()
	if path == "" {
		return
	}
	f, ferr := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if ferr != nil {
		return
	}
	defer f.Close()
	_, _ = f.WriteString(time.Now().Format(time.RFC3339) + " " + context + ": " + err.Error() + "\n")
}

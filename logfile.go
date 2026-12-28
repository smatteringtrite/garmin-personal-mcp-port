package main

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
)

// logMaxLine: the longest log line, in bytes.
const logMaxLine = 2000

// logText makes one safe line of a message: text from Garmin or from a tool argument can hold line
// breaks or control characters, which would forge lines or act on a terminal that shows the log.
func logText(message string) string {
	message = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f || (r >= 0x80 && r < 0xa0) || r == 0x2028 || r == 0x2029 {
			return ' '
		}
		return r
	}, strings.ToValidUTF8(message, "?"))
	if len(message) > logMaxLine {
		message = strings.ToValidUTF8(message[:logMaxLine], "") + "..."
	}
	return message
}

// Past this size the log moves to "<file>.1", replacing the one before, and a new log starts.
const logMaxBytes = 1_000_000

// logDir is the folder of the server log, relative to the home folder (the original's).
const logDir = ".cache/garmin-personal-mcp"

var logMu sync.Mutex

// tighten makes an existing file or folder private. A link is left alone, and a failure does not stop the log.
func tighten(path string, mode os.FileMode) {
	st, err := os.Lstat(path)
	if err == nil && st.Mode()&os.ModeSymlink == 0 && st.Mode().Perm()&0o077 != 0 {
		_ = os.Chmod(path, mode)
	}
}

// isoTime is Date.prototype.toISOString.
func isoTime(t time.Time) string { return t.UTC().Format("2006-01-02T15:04:05.000Z") }

// logf writes one line to the log file. stdout carries MCP messages only, so the log goes to a file.
// The key and the token are never passed to it. A log that cannot be written never breaks the server.
// Unlike the original, the folder and the file are always private (0700, 0600), whatever the umask.
func logLine(level, message string) {
	logMu.Lock()
	defer logMu.Unlock()
	file := filepath.Join(homeDir(), logDir, "garmin-personal-mcp.log")
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return
	}
	// also when an older version made them open to others
	tighten(filepath.Dir(file), 0o700)
	tighten(file, 0o600)
	if st, err := os.Stat(file); err == nil && st.Size() > logMaxBytes {
		if os.Rename(file, file+".1") != nil {
			return
		}
	}
	// O_NOFOLLOW: a link in place of the log is not written through
	f, err := os.OpenFile(file, os.O_APPEND|os.O_CREATE|os.O_WRONLY|syscall.O_NOFOLLOW, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	f.WriteString(isoTime(time.Now()) + " " + level + " " + logText(message) + "\n")
}

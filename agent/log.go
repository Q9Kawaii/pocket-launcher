package main

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"sync"
	"time"
)

const maxLogSize = 1 << 20

var (
	logMu   sync.Mutex
	logFile *os.File
	logSize int64
	logPath string
)

func initLog(dir string) {
	logMu.Lock()
	defer logMu.Unlock()
	logPath = filepath.Join(dir, "agent.log")
	openLog()
}

func openLog() {
	f, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return
	}
	logFile = f
	if st, err := f.Stat(); err == nil {
		logSize = st.Size()
	}
}

// logf writes one line to agent.log, rotating at about 1 MB (one .old kept).
func logf(format string, args ...any) {
	logMu.Lock()
	defer logMu.Unlock()
	if logFile == nil {
		return
	}
	line := fmt.Sprintf("%s %s\n", time.Now().Format("2006-01-02 15:04:05"), fmt.Sprintf(format, args...))
	if logSize+int64(len(line)) > maxLogSize {
		logFile.Close()
		os.Remove(logPath + ".old")
		os.Rename(logPath, logPath+".old")
		openLog()
		if logFile == nil {
			return
		}
	}
	n, _ := logFile.WriteString(line)
	logSize += int64(n)
}

func queryEscape(s string) string { return url.QueryEscape(s) }

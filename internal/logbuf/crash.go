package logbuf

import (
	"io"
	"os"
	"path/filepath"
	"strings"
)

const (
	defaultCrashTailLines = 80
	defaultCrashTailBytes = 16 * 1024
)

// ReadPreviousCrash inspects `<logDir>/logs/servidor-anterior.log` (falling back to
// `servidor.log`) and returns a sanitized, secret-redacted tail for post-crash diagnosis.
func ReadPreviousCrash(logDir string, maxLines, maxBytes int) *CrashTail {
	if strings.TrimSpace(logDir) == "" {
		return nil
	}
	if maxLines <= 0 {
		maxLines = defaultCrashTailLines
	}
	if maxBytes <= 0 {
		maxBytes = defaultCrashTailBytes
	}

	logsDir := filepath.Join(logDir, "logs")
	candidates := []string{"servidor-anterior.log", "servidor.log"}
	for _, name := range candidates {
		full := filepath.Join(logsDir, name)
		tail := readSanitizedFileTail(full, name, maxLines, maxBytes)
		if tail != nil {
			return tail
		}
	}
	return nil
}

func readSanitizedFileTail(path, label string, maxLines, maxBytes int) *CrashTail {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil || info.IsDir() || info.Size() == 0 {
		return nil
	}

	truncated := false
	size := info.Size()
	readSize := size
	if readSize > int64(maxBytes) {
		readSize = int64(maxBytes)
		truncated = true
		if _, err := f.Seek(size-readSize, io.SeekStart); err != nil {
			return nil
		}
	}

	raw, err := io.ReadAll(io.LimitReader(f, readSize))
	if err != nil || len(raw) == 0 {
		return nil
	}

	text := strings.ReplaceAll(string(raw), "\r\n", "\n")
	text = strings.TrimRight(text, "\n")
	if text == "" {
		return nil
	}

	lines := strings.Split(text, "\n")
	if truncated && len(lines) > 1 {
		// Drop partial first line produced by mid-line seek.
		lines = lines[1:]
	}
	if len(lines) > maxLines {
		lines = lines[len(lines)-maxLines:]
		truncated = true
	}

	sanitized := make([]string, 0, len(lines))
	for _, line := range lines {
		clean := RedactInlineSecrets(StripControlChars(line, false))
		if clean != "" {
			sanitized = append(sanitized, clean)
		}
	}
	if len(sanitized) == 0 {
		return nil
	}

	return &CrashTail{
		File:      label,
		Lines:     len(sanitized),
		Truncated: truncated,
		Content:   strings.Join(sanitized, "\n"),
	}
}

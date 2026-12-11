// Package fileio — работа с текстовыми файлами и JSON.
package fileio

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/student/linkshort/internal/model"
)

// VisitLog — текстовый журнал переходов (одна строка на переход).
type VisitLog struct {
	mu sync.Mutex
	f  *os.File
}

func OpenVisitLog(path string) (*VisitLog, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return nil, err
	}
	return &VisitLog{f: f}, nil
}

var cleaner = strings.NewReplacer("\t", " ", "\n", " ", "\r", " ")

// Append дописывает строку в журнал. Безопасно вызывать из нескольких горутин.
func (l *VisitLog) Append(ev model.VisitEvent) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	_, err := fmt.Fprintf(l.f, "%s\t%s\t%s\t%s\n",
		ev.At.UTC().Format(time.RFC3339), ev.Code, ev.IP, cleaner.Replace(ev.UserAgent))
	return err
}

func (l *VisitLog) Close() error { return l.f.Close() }

// ExportJSON записывает список ссылок в формате JSON.
func ExportJSON(w io.Writer, links []model.Link) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(links)
}

// ReadURLsFromTXT читает URL из текстового файла: по одному на строку,
// пустые строки и строки, начинающиеся с #, пропускаются.
func ReadURLsFromTXT(path string) ([]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	var urls []string
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		urls = append(urls, line)
	}
	return urls, sc.Err()
}

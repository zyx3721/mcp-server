package audit

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"time"
)

type Record struct {
	Timestamp    string         `json:"timestamp"`
	Tool         string         `json:"tool"`
	QueryID      string         `json:"query_id"`
	DurationMS   int64          `json:"duration_ms"`
	Status       string         `json:"status"`
	Retryable    bool           `json:"retryable,omitempty"`
	ErrorCode    string         `json:"error_code,omitempty"`
	Message      string         `json:"message,omitempty"`
	Request      map[string]any `json:"request,omitempty"`
	ResponseMeta map[string]any `json:"response_meta,omitempty"`
}

type Auditor struct {
	enabled bool
	path    string
	mu      sync.Mutex
}

func New(enabled bool, path string) *Auditor {
	return &Auditor{
		enabled: enabled,
		path:    path,
	}
}

func (a *Auditor) Enabled() bool {
	return a != nil && a.enabled
}

func (a *Auditor) Write(record Record) error {
	if a == nil || !a.enabled {
		return nil
	}

	record.Timestamp = time.Now().Format(time.RFC3339Nano)
	payload, err := json.Marshal(record)
	if err != nil {
		return err
	}

	if err := os.MkdirAll(filepath.Dir(a.path), 0o755); err != nil {
		return err
	}

	a.mu.Lock()
	defer a.mu.Unlock()

	file, err := os.OpenFile(a.path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer file.Close()

	if _, err := file.Write(append(payload, '\n')); err != nil {
		return err
	}
	return nil
}

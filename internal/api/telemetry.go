package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

type LogEntry struct {
	Timestamp int64  `json:"timestamp"`
	Source    string `json:"source"` // "app", "worker", "backend"
	Level     string `json:"level"`  // "INFO", "WARN", "ERROR", "DEBUG"
	Tag       string `json:"tag"`    // e.g. "Network", "Player", "Search", "Session"
	Message   string `json:"message"`
	Details   any    `json:"details,omitempty"`
}

type TelemetryStore struct {
	mu      sync.RWMutex
	entries []LogEntry
	maxSize int
}

var GlobalTelemetry = NewTelemetryStore(400)

func NewTelemetryStore(maxSize int) *TelemetryStore {
	return &TelemetryStore{
		entries: make([]LogEntry, 0, maxSize),
		maxSize: maxSize,
	}
}

func (s *TelemetryStore) Log(source, level, tag, message string, details any) {
	s.mu.Lock()
	defer s.mu.Unlock()
	entry := LogEntry{
		Timestamp: time.Now().UnixMilli(),
		Source:    source,
		Level:     level,
		Tag:       tag,
		Message:   message,
		Details:   details,
	}
	if len(s.entries) >= s.maxSize {
		s.entries = s.entries[1:]
	}
	s.entries = append(s.entries, entry)
}

func (s *TelemetryStore) GetRecent(limit int, sourceFilter, levelFilter string) []LogEntry {
	s.mu.RLock()
	defer s.mu.RUnlock()

	var filtered []LogEntry
	for _, it := range s.entries {
		if sourceFilter != "" && !strings.EqualFold(it.Source, sourceFilter) {
			continue
		}
		if levelFilter != "" && !strings.EqualFold(it.Level, levelFilter) {
			continue
		}
		filtered = append(filtered, it)
	}

	if limit <= 0 || limit > len(filtered) {
		return filtered
	}
	return filtered[len(filtered)-limit:]
}

func (s *TelemetryStore) Clear() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.entries = s.entries[:0]
}

// HandleIngestTelemetry handles POST /v1/telemetry
func (s *Server) HandleIngestTelemetry(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		errorResponse(w, http.StatusMethodNotAllowed, "POST required")
		return
	}

	var payload struct {
		Entries []LogEntry `json:"entries"`
		// Or single log entry format
		LogEntry
	}

	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		errorResponse(w, http.StatusBadRequest, "invalid telemetry JSON payload")
		return
	}

	if len(payload.Entries) > 0 {
		for _, e := range payload.Entries {
			src := e.Source
			if src == "" {
				src = "app"
			}
			lvl := e.Level
			if lvl == "" {
				lvl = "INFO"
			}
			GlobalTelemetry.Log(src, lvl, e.Tag, e.Message, e.Details)
		}
	} else if payload.Message != "" {
		src := payload.Source
		if src == "" {
			src = "app"
		}
		lvl := payload.Level
		if lvl == "" {
			lvl = "INFO"
		}
		GlobalTelemetry.Log(src, lvl, payload.Tag, payload.Message, payload.Details)
	}

	jsonResponse(w, http.StatusOK, map[string]any{"status": "ok"})
}

// HandleGetTelemetry handles GET /v1/telemetry (JSON format)
func (s *Server) HandleGetTelemetry(w http.ResponseWriter, r *http.Request) {
	limitStr := r.URL.Query().Get("limit")
	limit := 100
	if l, err := strconv.Atoi(limitStr); err == nil && l > 0 {
		limit = l
	}
	src := r.URL.Query().Get("source")
	lvl := r.URL.Query().Get("level")

	entries := GlobalTelemetry.GetRecent(limit, src, lvl)
	jsonResponse(w, http.StatusOK, map[string]any{
		"count": len(entries),
		"logs":  entries,
	})
}

// HandlePlainLogs handles GET /v1/logs (human-readable plain text)
func (s *Server) HandlePlainLogs(w http.ResponseWriter, r *http.Request) {
	limitStr := r.URL.Query().Get("limit")
	limit := 150
	if l, err := strconv.Atoi(limitStr); err == nil && l > 0 {
		limit = l
	}
	src := r.URL.Query().Get("source")
	lvl := r.URL.Query().Get("level")

	entries := GlobalTelemetry.GetRecent(limit, src, lvl)
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(http.StatusOK)

	fmt.Fprintf(w, "=== CNC VERSE STREAM SERVICE UNIFIED TELEMETRY (Last %d logs) ===\n\n", len(entries))
	for _, it := range entries {
		t := time.UnixMilli(it.Timestamp).Format("15:04:05.000")
		detailsStr := ""
		if it.Details != nil {
			if b, err := json.Marshal(it.Details); err == nil && string(b) != "{}" && string(b) != "null" {
				detailsStr = fmt.Sprintf(" | %s", string(b))
			}
		}
		fmt.Fprintf(w, "[%s] [%-7s] [%-5s] [%-12s] %s%s\n",
			t, strings.ToUpper(it.Source), strings.ToUpper(it.Level), it.Tag, it.Message, detailsStr)
	}
}

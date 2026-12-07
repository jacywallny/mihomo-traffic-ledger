package main

import (
	"context"
	"errors"
	"net"
	"net/http"
	"strings"
)

const (
	codexRuntimeHost     = "persistent.oaistatic.com"
	codexDesktopProcess = "chatgpt.exe"
	codexCLIProcess     = "codex.exe"
)

type codexTrafficBytes struct {
	Upload   int64 `json:"upload"`
	Download int64 `json:"download"`
}

type codexAppUsage struct {
	Process string            `json:"process"`
	Runtime codexTrafficBytes `json:"runtime"`
	Other   codexTrafficBytes `json:"other"`
}

type codexRuntimeUsage struct {
	Host    string            `json:"host"`
	Runtime codexTrafficBytes `json:"runtime"`
	Apps    []codexAppUsage   `json:"apps"`
}

func (s *service) handleCodexRuntimeUsage(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeMethodNotAllowed(w)
		return
	}
	start, end, err := windowsUsageRange(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	result, err := s.queryCodexRuntimeUsage(r.Context(), start, end)
	if err != nil {
		writeError(w, http.StatusInternalServerError, errors.New("Codex connection usage is unavailable"))
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, result)
}

func (s *service) queryCodexRuntimeUsage(ctx context.Context, start, end int64) (codexRuntimeUsage, error) {
	result := codexRuntimeUsage{Host: codexRuntimeHost, Apps: make([]codexAppUsage, 0, 2)}
	desktop := codexAppUsage{Process: "ChatGPT.exe"}
	cli := codexAppUsage{Process: codexCLIProcess}
	apps := map[string]*codexAppUsage{codexDesktopProcess: &desktop, codexCLIProcess: &cli}
	add := func(app *codexAppUsage, host string, upload, download int64) {
		totals := &app.Other
		host = strings.TrimSpace(host)
		if name, _, err := net.SplitHostPort(host); err == nil {
			host = name
		}
		if strings.EqualFold(strings.TrimSuffix(host, "."), codexRuntimeHost) {
			totals = &app.Runtime
			result.Runtime.Upload += upload
			result.Runtime.Download += download
		}
		totals.Upload += upload
		totals.Download += download
	}

	// A flush moves entries from the buffer into SQLite. Keep the two reads together.
	s.aggregateFlushMu.Lock()
	defer s.aggregateFlushMu.Unlock()
	rows, err := s.db.QueryContext(ctx, `
		SELECT LOWER(TRIM(process)), host, SUM(upload), SUM(download)
		FROM traffic_aggregated
		WHERE bucket_end > ? AND bucket_start < ? AND LOWER(TRIM(process)) IN (?, ?)
		GROUP BY LOWER(TRIM(process)), host
	`, start, end, codexDesktopProcess, codexCLIProcess)
	if err != nil {
		return result, err
	}
	defer rows.Close()
	for rows.Next() {
		var process, host string
		var upload, download int64
		if err := rows.Scan(&process, &host, &upload, &download); err != nil {
			return result, err
		}
		add(apps[process], host, upload, download)
	}
	if err := rows.Err(); err != nil {
		return result, err
	}
	for _, entry := range s.snapshotAggregateEntries(func(entry *aggregatedEntry) bool {
		return entry.BucketEnd > start && entry.BucketStart < end && apps[strings.ToLower(strings.TrimSpace(entry.Process))] != nil
	}) {
		add(apps[strings.ToLower(strings.TrimSpace(entry.Process))], entry.Host, entry.Upload, entry.Download)
	}
	for _, app := range []codexAppUsage{desktop, cli} {
		if app.Runtime != (codexTrafficBytes{}) || app.Other != (codexTrafficBytes{}) {
			result.Apps = append(result.Apps, app)
		}
	}
	return result, nil
}

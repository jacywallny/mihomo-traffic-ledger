package main

import (
	"context"
	"errors"
	"net/http"
	"time"
)

type windowsClashUsage struct {
	Start           int64  `json:"start"`
	End             int64  `json:"end"`
	Upload          uint64 `json:"upload"`
	Download        uint64 `json:"download"`
	MatchedProfiles int    `json:"matchedProfiles"`
	FailedProfiles  int    `json:"failedProfiles"`
}

var errWindowsUsageUnavailable = errors.New("Windows network usage data is unavailable")

func windowsUsageHandler(read func(context.Context, int64, int64) (windowsClashUsage, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writeMethodNotAllowed(w)
			return
		}
		start, end, err := parseTimeRange(r)
		now := time.Now().UnixMilli()
		if err != nil || start >= now || end <= start || end-start > (31*24*time.Hour).Milliseconds() {
			writeError(w, http.StatusBadRequest, errors.New("choose a time range of up to 31 days"))
			return
		}
		end = min(end, now)
		ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
		defer cancel()
		result, err := read(ctx, start, end)
		if err != nil {
			writeError(w, http.StatusServiceUnavailable, errWindowsUsageUnavailable)
			return
		}
		result.Start, result.End = start, end
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, http.StatusOK, result)
	}
}

package main

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"os"
	"strings"
	"time"
)

type windowsAppUsage struct {
	Name     string `json:"name"`
	Upload   uint64 `json:"upload"`
	Download uint64 `json:"download"`
}

type windowsClashUsage struct {
	Start           int64  `json:"start"`
	End             int64  `json:"end"`
	Upload          uint64 `json:"upload"`
	Download        uint64 `json:"download"`
	MatchedProfiles int    `json:"matchedProfiles"`
	FailedProfiles  int    `json:"failedProfiles"`
	Apps            []windowsAppUsage `json:"apps,omitempty"`
}

var errWindowsUsageUnavailable = errors.New("Windows network usage data is unavailable")

func windowsUsageRange(r *http.Request) (int64, int64, error) {
	start, end, err := parseTimeRange(r)
	now := time.Now().UnixMilli()
	if err != nil || start >= now || end <= start || end-start > (31*24*time.Hour).Milliseconds() {
		return 0, 0, errors.New("choose a time range of up to 31 days")
	}
	return start, min(end, now), nil
}

// The app list and log estimates describe this machine, even if the ledger is served on a LAN.
func requireLocalHistory(w http.ResponseWriter, r *http.Request) bool {
	w.Header().Del("Access-Control-Allow-Origin")
	w.Header().Set("Cache-Control", "no-store")
	if r.Header.Get("Sec-Fetch-Site") == "cross-site" {
		writeError(w, http.StatusForbidden, errors.New("local history is only available from this device"))
		return false
	}
	remote, _, _ := net.SplitHostPort(r.RemoteAddr)
	host, _, err := net.SplitHostPort(r.Host)
	if err != nil {
		host = strings.Trim(r.Host, "[]")
	}
	if !net.ParseIP(remote).IsLoopback() || !(strings.EqualFold(host, "localhost") || net.ParseIP(host).IsLoopback()) {
		writeError(w, http.StatusForbidden, errors.New("local history is only available from this device"))
		return false
	}
	return true
}

func windowsUsageHandler(read func(context.Context, int64, int64, bool) (windowsClashUsage, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writeMethodNotAllowed(w)
			return
		}
		includeApps := r.URL.Query().Get("apps") == "1"
		if includeApps && !requireLocalHistory(w, r) {
			return
		}
		start, end, err := windowsUsageRange(r)
		if err != nil {
			writeError(w, http.StatusBadRequest, err)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
		defer cancel()
		result, err := read(ctx, start, end, includeApps)
		if err != nil {
			writeError(w, http.StatusServiceUnavailable, errWindowsUsageUnavailable)
			return
		}
		result.Start, result.End = start, end
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, http.StatusOK, result)
	}
}

type windowsUsageEstimate struct {
	Label    string `json:"label"`
	Start    int64  `json:"start"`
	End      int64  `json:"end"`
	Download uint64 `json:"download"`
	Note     string `json:"note"`
}

func windowsUsageEstimatesHandler(path string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writeMethodNotAllowed(w)
			return
		}
		if !requireLocalHistory(w, r) {
			return
		}
		start, end, err := windowsUsageRange(r)
		if err != nil {
			writeError(w, http.StatusBadRequest, err)
			return
		}
		var estimates []windowsUsageEstimate
		data, err := os.ReadFile(path)
		if err == nil {
			err = json.Unmarshal(data, &estimates)
		} else if errors.Is(err, os.ErrNotExist) {
			err = nil
		}
		if err != nil {
			writeError(w, http.StatusServiceUnavailable, errors.New("local history estimates could not be read"))
			return
		}
		matches := make([]windowsUsageEstimate, 0)
		for _, estimate := range estimates {
			if strings.TrimSpace(estimate.Label) != "" && estimate.Start >= start &&
				estimate.End <= end && estimate.End > estimate.Start && estimate.Download > 0 {
				matches = append(matches, estimate)
			}
		}
		writeJSON(w, http.StatusOK, matches)
	}
}

package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	updateRepository = "jacywallny/mihomo-traffic-ledger"
	updateReleaseURL = "https://github.com/" + updateRepository + "/releases"
	updateAPIURL     = "https://api.github.com/repos/" + updateRepository + "/releases/latest"
)

// The installer build sets these to the actual package version and channel.
var buildVersion = "1.3.0"
var buildChannel = "development"

var numericVersion = regexp.MustCompile(`^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)([-.][0-9A-Za-z.-]+)?$`)

type updateStatus struct {
	CurrentVersion  string `json:"currentVersion"`
	Channel         string `json:"channel"`
	LatestVersion   string `json:"latestVersion,omitempty"`
	UpdateAvailable bool   `json:"updateAvailable"`
	ReleaseURL      string `json:"releaseURL,omitempty"`
	DownloadURL     string `json:"downloadURL,omitempty"`
	ChecksumURL     string `json:"checksumURL,omitempty"`
}

var updateHTTPClient = &http.Client{
	Timeout: 8 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

func handleAppUpdates(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeMethodNotAllowed(w)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	status := updateStatus{CurrentVersion: "v" + strings.TrimPrefix(buildVersion, "v"), Channel: buildChannel}
	if r.URL.Query().Get("check") == "1" {
		if err := fetchLatestUpdate(r.Context(), updateHTTPClient, &status); err != nil {
			writeError(w, http.StatusBadGateway, errors.New("无法读取 GitHub 正式版，请检查网络后重试"))
			return
		}
	}
	writeJSON(w, http.StatusOK, status)
}

func fetchLatestUpdate(ctx context.Context, client *http.Client, status *updateStatus) error {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, updateAPIURL, nil)
	if err != nil {
		return err
	}
	request.Header.Set("Accept", "application/vnd.github+json")
	request.Header.Set("User-Agent", "Mihomo-Traffic-Ledger")
	response, err := client.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("GitHub returned status %d", response.StatusCode)
	}

	var release struct {
		Tag        string `json:"tag_name"`
		Draft      bool   `json:"draft"`
		Prerelease bool   `json:"prerelease"`
		Assets     []struct {
			Name  string `json:"name"`
			State string `json:"state"`
		} `json:"assets"`
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, 1<<20)).Decode(&release); err != nil {
		return err
	}
	installed, err := updateVersionParts(strings.TrimPrefix(status.CurrentVersion, "v"))
	if err != nil {
		return err
	}
	stable := strings.TrimPrefix(release.Tag, "v")
	latest, err := updateVersionParts(stable)
	if err != nil || release.Draft || release.Prerelease || !strings.HasPrefix(release.Tag, "v") ||
		strings.Count(stable, ".") != 2 || strings.Contains(stable, "-") {
		return errors.New("GitHub returned an unexpected release tag")
	}

	status.LatestVersion = release.Tag
	status.UpdateAvailable = slices.Compare(latest[:], installed[:]) > 0
	status.ReleaseURL = updateReleaseURL + "/tag/" + release.Tag
	if !status.UpdateAvailable {
		return nil
	}
	installer := "Mihomo-Traffic-Ledger-Setup-" + release.Tag + ".exe"
	assetURL := updateReleaseURL + "/download/" + release.Tag + "/"
	for _, asset := range release.Assets {
		if asset.State != "uploaded" {
			continue
		}
		switch asset.Name {
		case installer:
			status.DownloadURL = assetURL + installer
		case installer + ".sha256":
			status.ChecksumURL = assetURL + installer + ".sha256"
		}
	}
	return nil
}

func updateVersionParts(version string) ([3]uint64, error) {
	var parts [3]uint64
	match := numericVersion.FindStringSubmatch(version)
	if match == nil {
		return parts, errors.New("invalid version")
	}
	for i := range parts {
		value, err := strconv.ParseUint(match[i+1], 10, 64)
		if err != nil {
			return parts, err
		}
		parts[i] = value
	}
	return parts, nil
}

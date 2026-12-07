package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestUpdateStatusUsesPackagedVersion(t *testing.T) {
	rec := httptest.NewRecorder()
	handleAppUpdates(rec, httptest.NewRequest(http.MethodGet, "/api/updates", nil))
	var got updateStatus
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusOK || rec.Header().Get("Cache-Control") != "no-store" ||
		got.CurrentVersion != "v"+buildVersion || got.Channel != buildChannel || got.LatestVersion != "" {
		t.Fatalf("invalid local version response: %d %+v", rec.Code, got)
	}
}

func TestFetchLatestUpdateWithStableWindowsAssets(t *testing.T) {
	client := &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		if req.URL.String() != updateAPIURL || req.Method != http.MethodGet || req.Header.Get("Authorization") != "" {
			t.Fatalf("unexpected upstream release request: %s %s", req.Method, req.URL)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{
			"tag_name":"v1.10.0","html_url":"https://untrusted.example/release","assets":[
				{"name":"Mihomo-Traffic-Ledger-Setup-v1.10.0.exe","state":"uploaded","browser_download_url":"https://untrusted.example/setup.exe"},
				{"name":"Mihomo-Traffic-Ledger-Setup-v1.10.0.exe.sha256","state":"uploaded"},
				{"name":"Mihomo-Traffic-Ledger-Setup-v1.9.99.exe","state":"uploaded"}
			]}`))}, nil
	})}
	got := updateStatus{CurrentVersion: "v1.9.99", Channel: "preview"}
	if err := fetchLatestUpdate(context.Background(), client, &got); err != nil {
		t.Fatal(err)
	}
	wantDownload := updateReleaseURL + "/download/v1.10.0/Mihomo-Traffic-Ledger-Setup-v1.10.0.exe"
	if got.LatestVersion != "v1.10.0" || got.ReleaseURL != updateReleaseURL+"/tag/v1.10.0" || !got.UpdateAvailable ||
		got.DownloadURL != wantDownload || got.ChecksumURL != wantDownload+".sha256" {
		t.Fatalf("wrong release or assets: %+v", got)
	}
	for _, current := range []string{"v1.10.0", "v1.10.0-preview.1", "v2.0.0"} {
		got := updateStatus{CurrentVersion: current, Channel: "preview"}
		if err := fetchLatestUpdate(context.Background(), client, &got); err != nil || got.UpdateAvailable || got.DownloadURL != "" {
			t.Fatalf("same or older release must not offer an installer: %+v %v", got, err)
		}
	}
}

func TestFetchLatestUpdateRejectsInvalidOrUnavailableRelease(t *testing.T) {
	for _, tc := range []struct {
		code int
		body string
	}{
		{503, `{}`},
		{200, `{"tag_name":"v1.5.0-preview","prerelease":true}`},
		{200, `{"tag_name":"v1.5.0","draft":true}`},
		{200, `{"tag_name":"v1.5.0/unsafe"}`},
		{200, `{"tag_name":""}`},
		{200, `not JSON`},
	} {
		client := &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: tc.code, Body: io.NopCloser(strings.NewReader(tc.body))}, nil
		})}
		got := updateStatus{CurrentVersion: "v1.3.0"}
		if err := fetchLatestUpdate(context.Background(), client, &got); err == nil || got.LatestVersion != "" || got.UpdateAvailable {
			t.Fatalf("invalid release passed: HTTP %d %s %+v", tc.code, tc.body, got)
		}
	}
}

package update

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestCompareVersions(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"0.1.0", "0.2.0", -1},
		{"v0.10.0", "0.9.9", 1},
		{"1.2.3", "v1.2.3", 0},
		{"1.2.3-beta.1", "1.2.3", 0},
		{"dev", "1.0.0", 0},
	}
	for _, tc := range cases {
		if got := compareVersions(tc.a, tc.b); got != tc.want {
			t.Fatalf("compareVersions(%q, %q) = %d，期望 %d", tc.a, tc.b, got, tc.want)
		}
	}
}

func TestCheckerFetchesLatestAndCaches(t *testing.T) {
	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if got := r.Header.Get("User-Agent"); got != "ProtoMock/0.1.0" {
			t.Errorf("User-Agent = %q", got)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"tag_name":     "v0.2.0",
			"name":         "ProtoMock v0.2.0",
			"html_url":     "https://github.com/515xmmxl/ProtoMock/releases/tag/v0.2.0",
			"published_at": "2026-01-01T00:00:00Z",
			"body":         "更新说明",
			"assets": []map[string]string{
				{"name": "ProtoMock-Setup-0.2.0-win-x64.exe", "browser_download_url": "https://example.com/setup.exe"},
				{"name": "ProtoMock_0.2.0_windows_x86_64.zip", "browser_download_url": "https://example.com/win.zip"},
				{"name": "ProtoMock_0.2.0_darwin_arm64.tar.gz", "browser_download_url": "https://example.com/darwin-arm64.tar.gz"},
				{"name": "ProtoMock_0.2.0_linux_amd64.deb", "browser_download_url": "https://example.com/linux.deb"},
			},
		})
	}))
	defer server.Close()

	checker := NewChecker("0.1.0")
	checker.sources = []updateSource{{apiURL: server.URL}}
	checker.client = server.Client()

	info := checker.Check(context.Background(), false)
	if info.Error != "" || !info.HasUpdate || info.Latest != "0.2.0" {
		t.Fatalf("更新检查结果异常: %+v", info)
	}
	if info.ReleaseURL == "" || info.DownloadURL == "" || !strings.HasPrefix(info.DownloadURL, "https://example.com/") {
		t.Fatalf("发布地址异常: %+v", info)
	}

	if again := checker.Check(context.Background(), false); again.Latest != "0.2.0" || hits.Load() != 1 {
		t.Fatalf("缓存未生效: hits=%d", hits.Load())
	}
	_ = checker.Check(context.Background(), true)
	if hits.Load() != 2 {
		t.Fatalf("强制检查应重新请求: hits=%d", hits.Load())
	}
}

func TestCheckerAlreadyLatestAndDevVersion(t *testing.T) {
	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"tag_name": "v0.1.0",
			"html_url": "https://github.com/515xmmxl/ProtoMock/releases/tag/v0.1.0",
		})
	}))
	defer server.Close()

	checker := NewChecker("0.1.0")
	checker.sources = []updateSource{{apiURL: server.URL}}
	checker.client = server.Client()
	info := checker.Check(context.Background(), false)
	if info.Error != "" || info.HasUpdate || info.Latest != "0.1.0" {
		t.Fatalf("已是最新版本时应无更新: %+v", info)
	}

	devChecker := NewChecker("dev")
	devChecker.sources = []updateSource{{apiURL: server.URL}}
	devChecker.client = server.Client()
	before := hits.Load()
	devInfo := devChecker.Check(context.Background(), true)
	if devInfo.Error != "" || devInfo.HasUpdate || hits.Load() != before {
		t.Fatalf("开发版本应跳过网络检查: %+v hits=%d", devInfo, hits.Load())
	}
}

func TestCheckerHandlesError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	}))
	defer server.Close()

	checker := NewChecker("0.1.0")
	checker.sources = []updateSource{{apiURL: server.URL}}
	checker.client = server.Client()
	info := checker.Check(context.Background(), true)
	if info.HasUpdate || !strings.Contains(info.Error, "HTTP 500") {
		t.Fatalf("错误处理异常: %+v", info)
	}
}

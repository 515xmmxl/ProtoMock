package update

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	giteeEndpoint  = "https://gitee.com/api/v5/repos/xlma-pub/ProtoMock/releases/latest"
	giteeWebBase   = "https://gitee.com/xlma-pub/ProtoMock/releases"
	githubEndpoint = "https://api.github.com/repos/515xmmxl/ProtoMock/releases/latest"
	githubWebBase  = "https://github.com/515xmmxl/ProtoMock/releases"
	defaultTTL     = 6 * time.Hour
	requestTimeout = 8 * time.Second
	maxNotesRunes  = 2000
)

type updateSource struct {
	name    string
	apiURL  string
	webBase string
}

// Info 描述一次更新检查结果，同时作为 /api/update-check 的响应体。
type Info struct {
	Current     string `json:"current"`
	Latest      string `json:"latest,omitempty"`
	HasUpdate   bool   `json:"has_update"`
	ReleaseURL  string `json:"release_url,omitempty"`
	ReleaseName string `json:"release_name,omitempty"`
	PublishedAt string `json:"published_at,omitempty"`
	Notes       string `json:"notes,omitempty"`
	DownloadURL string `json:"download_url,omitempty"`
	Source      string `json:"source,omitempty"`
	Error       string `json:"error,omitempty"`
	CheckedAt   string `json:"checked_at,omitempty"`
}

// Checker 依次查询 Gitee、GitHub Releases 最新稳定版本并缓存结果，避免频繁请求触发限流。
type Checker struct {
	current string
	sources []updateSource
	client  *http.Client
	ttl     time.Duration
	now     func() time.Time

	mu       sync.Mutex
	cached   *Info
	cachedAt time.Time
}

func NewChecker(current string) *Checker {
	return &Checker{
		current: strings.TrimSpace(current),
		sources: []updateSource{
			{name: "gitee", apiURL: giteeEndpoint, webBase: giteeWebBase},
			{name: "github", apiURL: githubEndpoint, webBase: githubWebBase},
		},
		client: &http.Client{Timeout: requestTimeout},
		ttl:    defaultTTL,
		now:    time.Now,
	}
}

// Check 返回更新检查结果；force 为 true 时忽略缓存重新请求（用于手动检查）。
func (c *Checker) Check(ctx context.Context, force bool) Info {
	c.mu.Lock()
	defer c.mu.Unlock()

	if !force && c.cached != nil && c.now().Sub(c.cachedAt) < c.ttl {
		return *c.cached
	}

	now := c.now()
	info := Info{Current: c.current, CheckedAt: now.UTC().Format(time.RFC3339)}
	// 开发版本没有可比对的发布版本号，直接跳过网络请求
	if isReleaseVersion(c.current) {
		latest, err := c.fetchLatest(ctx)
		if err != nil {
			info.Error = "检查更新失败: " + err.Error()
		} else {
			info.Latest = latest.Version
			info.ReleaseURL = latest.ReleaseURL
			info.ReleaseName = latest.ReleaseName
			info.PublishedAt = latest.PublishedAt
			info.Notes = truncateNotes(latest.Notes)
			info.DownloadURL = latest.DownloadURL
			info.Source = latest.Source
			info.HasUpdate = compareVersions(c.current, latest.Version) < 0
		}
	}

	c.cached = &info
	c.cachedAt = now
	return info
}

type releaseData struct {
	Version     string
	ReleaseURL  string
	ReleaseName string
	PublishedAt string
	Notes       string
	DownloadURL string
	Source      string
	hasAsset    bool
}

type releaseAPIResponse struct {
	TagName     string `json:"tag_name"`
	Name        string `json:"name"`
	HTMLURL     string `json:"html_url"`
	PublishedAt string `json:"published_at"`
	CreatedAt   string `json:"created_at"`
	Body        string `json:"body"`
	Assets      []struct {
		Name               string `json:"name"`
		BrowserDownloadURL string `json:"browser_download_url"`
	} `json:"assets"`
}

// fetchLatest 按优先级尝试各更新源：优先采用提供当前平台安装包的源（Gitee 优先，加速国内下载）；
// 当前源缺少匹配资产时继续尝试后续源并取版本更高者，全部失败时汇总错误。
func (c *Checker) fetchLatest(ctx context.Context) (*releaseData, error) {
	var best *releaseData
	failures := make([]string, 0, len(c.sources))
	for _, source := range c.sources {
		data, err := c.fetchFrom(ctx, source)
		if err != nil {
			failures = append(failures, err.Error())
			continue
		}
		if best == nil || compareVersions(data.Version, best.Version) > 0 {
			best = data
		}
		// 已找到匹配当前平台的下载地址，直接采用，避免继续访问可能较慢的更新源
		if best.hasAsset {
			return best, nil
		}
	}
	if best != nil {
		return best, nil
	}
	if len(failures) == 0 {
		return nil, fmt.Errorf("未配置更新源")
	}
	return nil, fmt.Errorf("%s", strings.Join(failures, "；"))
}

func (c *Checker) fetchFrom(ctx context.Context, source updateSource) (*releaseData, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, source.apiURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "ProtoMock/"+c.current)

	resp, err := c.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("更新源返回 HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	var release releaseAPIResponse
	if err := json.Unmarshal(body, &release); err != nil {
		return nil, fmt.Errorf("解析发布信息失败: %w", err)
	}
	version := strings.TrimPrefix(strings.TrimSpace(release.TagName), "v")
	if !isReleaseVersion(version) {
		return nil, fmt.Errorf("最新发布版本号无效: %s", release.TagName)
	}

	// Gitee 接口不返回 html_url / published_at，回退到仓库发行版路径与创建时间
	releaseURL := strings.TrimSpace(release.HTMLURL)
	if releaseURL == "" && source.webBase != "" {
		releaseURL = source.webBase + "/tag/" + strings.TrimSpace(release.TagName)
	}
	publishedAt := release.PublishedAt
	if publishedAt == "" {
		publishedAt = release.CreatedAt
	}
	result := &releaseData{
		Version:     version,
		ReleaseURL:  releaseURL,
		ReleaseName: strings.TrimSpace(release.Name),
		PublishedAt: publishedAt,
		Notes:       release.Body,
		Source:      source.name,
	}
	if result.ReleaseName == "" {
		result.ReleaseName = "ProtoMock " + release.TagName
	}
	assets := make([]releaseAsset, 0, len(release.Assets))
	for _, asset := range release.Assets {
		assets = append(assets, releaseAsset{Name: asset.Name, URL: asset.BrowserDownloadURL})
	}
	result.DownloadURL = selectDownloadURL(assets)
	if result.DownloadURL != "" {
		result.hasAsset = true
	} else {
		result.DownloadURL = result.ReleaseURL
	}
	return result, nil
}

type releaseAsset struct {
	Name string
	URL  string
}

// selectDownloadURL 按当前操作系统与架构挑选合适的发布产物，找不到时返回空字符串。
func selectDownloadURL(assets []releaseAsset) string {
	archName := runtime.GOARCH
	if runtime.GOARCH == "amd64" {
		archName = "x86_64"
	}
	lowerArch := strings.ToLower(archName)
	for _, asset := range assets {
		name := strings.ToLower(asset.Name)
		url := strings.TrimSpace(asset.URL)
		if url == "" {
			continue
		}
		switch runtime.GOOS {
		case "windows":
			if strings.HasPrefix(asset.Name, "ProtoMock-Setup-") && strings.HasSuffix(name, "-win-x64.exe") {
				return url
			}
			if strings.Contains(name, "windows") && strings.Contains(name, "x86_64") && strings.HasSuffix(name, ".zip") {
				return url
			}
		case "darwin":
			if strings.Contains(name, "darwin") && strings.Contains(name, strings.ToLower(runtime.GOARCH)) && strings.HasSuffix(name, ".tar.gz") {
				return url
			}
		case "linux":
			if strings.Contains(name, "linux") && (strings.Contains(name, strings.ToLower(runtime.GOARCH)) || strings.Contains(name, lowerArch)) {
				if strings.HasSuffix(name, ".deb") || strings.HasSuffix(name, ".tar.gz") {
					return url
				}
			}
		}
	}
	return ""
}

func truncateNotes(notes string) string {
	runes := []rune(notes)
	if len(runes) <= maxNotesRunes {
		return notes
	}
	return string(runes[:maxNotesRunes]) + "\n...(已截断)"
}

func parseVersion(raw string) ([3]int, bool) {
	value := strings.TrimPrefix(strings.TrimSpace(raw), "v")
	if i := strings.IndexAny(value, "-+"); i >= 0 {
		value = value[:i]
	}
	parts := strings.Split(value, ".")
	if len(parts) != 3 {
		return [3]int{}, false
	}
	var parsed [3]int
	for i, part := range parts {
		if part == "" {
			return [3]int{}, false
		}
		n, err := strconv.Atoi(part)
		if err != nil || n < 0 {
			return [3]int{}, false
		}
		parsed[i] = n
	}
	return parsed, true
}

func isReleaseVersion(raw string) bool {
	_, ok := parseVersion(raw)
	return ok
}

func compareVersions(a, b string) int {
	va, okA := parseVersion(a)
	vb, okB := parseVersion(b)
	if !okA || !okB {
		return 0
	}
	for i := 0; i < 3; i++ {
		if va[i] < vb[i] {
			return -1
		}
		if va[i] > vb[i] {
			return 1
		}
	}
	return 0
}

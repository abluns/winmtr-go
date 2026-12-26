// Package update 负责检查发行版（GitHub / GitCode）、下载新版程序并校验 SHA256。
// 发行版约定：附带 winmtr-go.exe 与对应的 .sha256 校验文件，或附件自带 SHA256。
package update

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/abluns/winmtr-go/internal/params"
	"github.com/abluns/winmtr-go/internal/updatemirror"
)

var (
	// ErrNoRelease 表示来源暂无正式发行版。
	ErrNoRelease = errors.New("暂无发行版")
	// ErrNoExecutable 表示最新发行版里没有 Windows 可执行文件。
	ErrNoExecutable = errors.New("发行版里没有 Windows 可执行文件")
	// ErrNoChecksum 表示发行版没有提供 SHA256 校验文件。
	ErrNoChecksum = errors.New("发行版缺少 SHA256 校验文件")
	// ErrSourceAuth 表示来源接口需要访问令牌。
	ErrSourceAuth = errors.New("更新源需要访问令牌")
)

// Source 是发行版托管平台。
type Source string

const (
	// SourceGitHub 是 GitHub Releases。
	SourceGitHub Source = "github"
	// SourceGitCode 是 GitCode 发行版。
	SourceGitCode Source = "gitcode"
)

// sourceSpec 描述一个来源的接口地址、查询参数与鉴权方式。
type sourceSpec struct {
	name           string
	base           string
	latest         string // owner、repo 的路径模板
	query          string
	accept         string
	latestManifest bool // 通过最新发行版附件 latest.json 获取版本与文件信息
}

// sourceSpecs 按界面展示顺序排列。
var sourceSpecs = []struct {
	id   Source
	spec sourceSpec
}{
	{SourceGitHub, sourceSpec{
		name: "GitHub", base: params.GitHubWeb,
		latest: "/%s/releases/latest/download/latest.json", accept: "application/json", latestManifest: true,
	}},
	{SourceGitCode, sourceSpec{
		name: "GitCode", base: params.GitCodeAPI,
		latest: "/repos/%s/releases/latest", query: "type=latest", accept: "application/json",
	}},
}

// Sources 按界面展示顺序返回全部来源。
func Sources() []Source {
	out := make([]Source, len(sourceSpecs))
	for i, s := range sourceSpecs {
		out[i] = s.id
	}
	return out
}

// SourceName 返回来源的显示名。
func SourceName(s Source) string {
	if spec, ok := lookupSource(s); ok {
		return spec.name
	}
	return string(s)
}

// NormalizeSource 把配置里的来源名归一为已知来源，空值或未知值退回 GitHub。
func NormalizeSource(s string) Source {
	v := Source(strings.ToLower(strings.TrimSpace(s)))
	if _, ok := lookupSource(v); ok {
		return v
	}
	return SourceGitHub
}

func lookupSource(s Source) (sourceSpec, bool) {
	for _, e := range sourceSpecs {
		if e.id == s {
			return e.spec, true
		}
	}
	return sourceSpec{}, false
}

// Client 查询发行版、下载并校验更新文件。查询与下载都走同一个传输层：直连
// GitHub 无响应时依次改走镜像。
type Client struct {
	api      *http.Client
	download *http.Client
}

// NewClient 返回更新客户端；mirror 为空则只直连。
func NewClient(mirror string) *Client {
	var mirrors []string
	if mirror != "" {
		mirrors = []string{mirror}
	}
	transport := updatemirror.New(mirrors)
	return &Client{
		api:      &http.Client{Timeout: params.UpdateAPITimeout, Transport: transport},
		download: &http.Client{Timeout: params.UpdateDownloadTimeout, Transport: transport},
	}
}

// ParseMirror 解析配置里的 CDN 加速地址：只能填一个 HTTPS 地址，末尾补上 "/"。
// 空值、多个地址（含逗号或空白分隔）或非 HTTPS 地址返回 false。
func ParseMirror(s string) (string, bool) {
	value := strings.TrimSpace(s)
	if value == "" || strings.ContainsAny(value, ", \t\r\n") {
		return "", false
	}
	u, err := url.Parse(value)
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return "", false
	}
	if !strings.HasSuffix(value, "/") {
		value += "/"
	}
	return value, true
}

// Asset 是发行版里的一个附件。
// GitCode 与 GitHub 会给上传的附件带上 size 与 digest（如 sha256:...），可直接用于完整性校验。
type Asset struct {
	Name   string `json:"name"`
	URL    string `json:"browser_download_url"`
	Type   string `json:"type"`
	Size   int64  `json:"size"`
	Digest string `json:"digest"`
}

// SHA256 返回附件自带的 SHA256；没有有效 digest 时返回 false。
func (a Asset) SHA256() (string, bool) {
	return parseSHA256(a.Digest)
}

// parseSHA256 解析 "sha256:..." 或裸十六进制形式的 SHA256。
func parseSHA256(v string) (string, bool) {
	d := strings.ToLower(strings.TrimSpace(v))
	d = strings.TrimSpace(strings.TrimPrefix(d, "sha256:"))
	if len(d) != 64 || !bareChecksum.MatchString(d) {
		return "", false
	}
	return d, true
}

// Release 是发行版接口返回的信息，统一表示 GitHub 与 GitCode 的版本字段。
type Release struct {
	TagName    string    `json:"tag_name"`
	Name       string    `json:"name"`
	Body       string    `json:"body"`
	CreatedAt  time.Time `json:"created_at"`
	Prerelease bool      `json:"prerelease"`
	Assets     []Asset   `json:"assets"`
}

// LatestFromSource 从指定来源查询本仓库的最新正式发行版。仓库没有发行版时返回 ErrNoRelease。
func (c *Client) LatestFromSource(ctx context.Context, s Source) (*Release, error) {
	spec, ok := lookupSource(s)
	if !ok {
		return nil, fmt.Errorf("未知的更新源 %q", s)
	}
	return c.latestFrom(ctx, spec, spec.base)
}

// LatestFromSourceBase 与 LatestFromSource 相同，但把来源的接口地址换成 base：
// 测试用它指向本地服务器，生产代码不需要。
func (c *Client) LatestFromSourceBase(ctx context.Context, s Source, base string) (*Release, error) {
	spec, ok := lookupSource(s)
	if !ok {
		return nil, fmt.Errorf("未知的更新源 %q", s)
	}
	return c.latestFrom(ctx, spec, base)
}

func (c *Client) latestFrom(ctx context.Context, spec sourceSpec, base string) (*Release, error) {
	u := strings.TrimRight(base, "/") + fmt.Sprintf(spec.latest, params.Repo)
	if spec.latestManifest {
		return c.latestFromManifest(ctx, u)
	}
	if spec.query != "" {
		u += "?" + spec.query
	}
	return c.fetchLatest(ctx, u, spec)
}

// manifestPlatform 是更新清单里 Windows 64 位程序的键名。
const manifestPlatform = "windows-amd64"

// manifestAsset 是更新清单里的可执行文件信息。
type manifestAsset struct {
	Name   string `json:"name"`
	URL    string `json:"url"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

// manifest 是发行版附件 latest.json 的结构。
type manifest struct {
	Version     string                   `json:"version"`
	Tag         string                   `json:"tag"`
	PublishedAt string                   `json:"published_at"`
	Notes       string                   `json:"notes"`
	Assets      map[string]manifestAsset `json:"assets"`
}

// latestFromManifest 读取最新发行版附件里的 latest.json，一次拿到版本、发布时间、
// 更新说明与附件地址/大小/SHA256。清单不调用 REST API，也能被 CDN 镜像代理。
func (c *Client) latestFromManifest(ctx context.Context, manifestURL string) (*Release, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, manifestURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", params.UserAgent)

	resp, err := c.api.Do(req)
	if err != nil {
		return nil, fmt.Errorf("请求发行版信息失败：%w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		return nil, ErrNoRelease
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		msg := strings.TrimSpace(string(body))
		if msg != "" {
			return nil, fmt.Errorf("请求发行版信息失败：HTTP %s（%s）", resp.Status, msg)
		}
		return nil, fmt.Errorf("请求发行版信息失败：HTTP %s", resp.Status)
	}

	var doc manifest
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&doc); err != nil {
		return nil, fmt.Errorf("解析更新清单失败：%w", err)
	}
	tag := strings.TrimSpace(doc.Tag)
	if tag == "" {
		return nil, fmt.Errorf("解析更新清单失败：缺少 tag")
	}
	entry, ok := doc.Assets[manifestPlatform]
	if !ok {
		return nil, ErrNoExecutable
	}
	name := strings.TrimSpace(entry.Name)
	assetURL := strings.TrimSpace(entry.URL)
	if !strings.HasSuffix(strings.ToLower(name), ".exe") || assetURL == "" {
		return nil, ErrNoExecutable
	}
	digest, ok := parseSHA256(entry.SHA256)
	if !ok {
		return nil, ErrNoChecksum
	}
	var createdAt time.Time
	if value := strings.TrimSpace(doc.PublishedAt); value != "" {
		parsed, err := time.Parse(time.RFC3339, value)
		if err != nil {
			return nil, fmt.Errorf("解析更新清单失败：published_at 无效：%w", err)
		}
		createdAt = parsed
	}
	return &Release{
		TagName:   tag,
		Name:      strings.TrimSpace(doc.Version),
		Body:      doc.Notes,
		CreatedAt: createdAt,
		Assets: []Asset{{
			Name:   name,
			URL:    assetURL,
			Size:   entry.Size,
			Digest: "sha256:" + digest,
		}},
	}, nil
}

// fetchLatest 请求发行版接口并解析结果。
func (c *Client) fetchLatest(ctx context.Context, u string, spec sourceSpec) (*Release, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	accept := spec.accept
	if accept == "" {
		accept = "application/json"
	}
	req.Header.Set("Accept", accept)
	req.Header.Set("User-Agent", params.UserAgent)

	resp, err := c.api.Do(req)
	if err != nil {
		return nil, fmt.Errorf("请求发行版信息失败：%w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		msg := strings.TrimSpace(string(body))
		if resp.StatusCode == http.StatusUnauthorized {
			return nil, ErrSourceAuth
		}
		if resp.StatusCode == http.StatusNotFound ||
			(resp.StatusCode == http.StatusBadRequest && strings.Contains(strings.ToLower(msg), "release not found")) {
			return nil, ErrNoRelease
		}
		if msg != "" {
			return nil, fmt.Errorf("请求发行版信息失败：HTTP %s（%s）", resp.Status, msg)
		}
		return nil, fmt.Errorf("请求发行版信息失败：HTTP %s", resp.Status)
	}

	var rel Release
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&rel); err != nil {
		return nil, fmt.Errorf("解析发行版信息失败：%w", err)
	}
	if rel.Prerelease || strings.TrimSpace(rel.TagName) == "" {
		return nil, ErrNoRelease
	}
	return &rel, nil
}

// WindowsAsset 返回发行版里的 Windows 程序，优先选择名字含 winmtr-go 的 exe。
func (r *Release) WindowsAsset() (Asset, error) {
	fallback := -1
	for i, a := range r.Assets {
		if strings.EqualFold(a.Type, "source") {
			continue
		}
		name := strings.ToLower(a.Name)
		if !strings.HasSuffix(name, ".exe") {
			continue
		}
		if strings.Contains(name, "winmtr-go") {
			return a, nil
		}
		if fallback < 0 {
			fallback = i
		}
	}
	if fallback >= 0 {
		return r.Assets[fallback], nil
	}
	return Asset{}, ErrNoExecutable
}

// ChecksumAsset 返回与 exe 配套的 SHA256 文件，支持常见的校验文件命名。
func (r *Release) ChecksumAsset(exeName string) (Asset, error) {
	candidates := []string{
		exeName + ".sha256",
		exeName + ".sha256.txt",
		"SHA256SUMS",
		"SHA256SUMS.txt",
		"sha256sums.txt",
		"checksums.txt",
		"checksums.sha256",
	}
	for _, want := range candidates {
		for _, a := range r.Assets {
			if strings.EqualFold(a.Name, want) {
				return a, nil
			}
		}
	}
	for _, a := range r.Assets {
		if strings.HasSuffix(strings.ToLower(a.Name), ".sha256") {
			return a, nil
		}
	}
	return Asset{}, ErrNoChecksum
}

// Checksum 返回用于校验 asset 的 SHA256。优先使用附件自带的 digest，
// 没有 digest 时再下载发行版里的校验文件。
func (c *Client) Checksum(ctx context.Context, r *Release, asset Asset) (string, error) {
	if h, ok := asset.SHA256(); ok {
		return h, nil
	}
	sumAsset, err := r.ChecksumAsset(asset.Name)
	if err != nil {
		return "", err
	}
	text, err := c.FetchText(ctx, sumAsset.URL, 1<<20)
	if err != nil {
		return "", err
	}
	return ParseChecksum(text, asset.Name)
}

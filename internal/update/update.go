// Package update 负责检查发行版（GitHub / GitCode）、下载新版程序并校验 SHA256。
// 发行版约定：附带 winmtr-go.exe 与对应的 .sha256 校验文件，或附件自带 SHA256。
package update

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/abluns/winmtr-go/internal/params"
	"github.com/abluns/winmtr-go/internal/updatemirror"
)

var (
	// ErrNoRelease 表示仓库还没有创建发行版。
	ErrNoRelease = errors.New("仓库还没有发布版本")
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

// sourceSpec 描述一个来源的接口地址与查询参数。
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

// Release 是发行版接口返回的信息，GitHub 与 GitCode 的字段基本一致。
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

var versionPattern = regexp.MustCompile(`\d+(?:\.\d+)*`)

// Version 是只保留数字段的版本号，用于比较。支持 主.次.修订 与
// 主.次.修订.序号（如 0.2.8.1），第四段用于同一天多次发布。
type Version struct {
	parts []int
}

// ParseVersion 从 "v0.1.0"、"0.1.0-beta"、"v0.2.8.1" 等字符串里提取数字版本。
func ParseVersion(s string) (Version, bool) {
	m := versionPattern.FindString(s)
	if m == "" {
		return Version{}, false
	}
	fields := strings.Split(m, ".")
	parts := make([]int, len(fields))
	for i, f := range fields {
		n, err := strconv.Atoi(f)
		if err != nil {
			return Version{}, false
		}
		parts[i] = n
	}
	return Version{parts: parts}, true
}

// String 返回 a.b.c 或 a.b.c.d 形式的版本号。
func (v Version) String() string {
	if len(v.parts) == 0 {
		return ""
	}
	out := make([]string, len(v.parts))
	for i, p := range v.parts {
		out[i] = strconv.Itoa(p)
	}
	return strings.Join(out, ".")
}

// Compare 比较两个版本号：v 小于 other 返回 -1，相等返回 0，大于返回 1。
func (v Version) Compare(other Version) int {
	n := len(v.parts)
	if len(other.parts) > n {
		n = len(other.parts)
	}
	for i := 0; i < n; i++ {
		a, b := 0, 0
		if i < len(v.parts) {
			a = v.parts[i]
		}
		if i < len(other.parts) {
			b = other.parts[i]
		}
		if a < b {
			return -1
		}
		if a > b {
			return 1
		}
	}
	return 0
}

// IsNewer 判断发行版是否比当前程序新。
// 只有版本号更大才算新。版本号相同时，仅当当前程序正是从该 tag 安装的，
// 且发行版比安装时间更晚（同版本重发）才提示，避免本地同版本构建误报更新。
func IsNewer(rel *Release, currentVersion, installedTag string, installedAt time.Time) bool {
	if rel == nil {
		return false
	}
	latest, ok := ParseVersion(rel.TagName)
	if !ok {
		return false
	}

	if installedTag != "" {
		if installed, ok := ParseVersion(installedTag); ok && installed.Compare(latest) == 0 {
			if installedAt.IsZero() {
				return false
			}
			return rel.CreatedAt.After(installedAt)
		}
	}

	current, ok := ParseVersion(currentVersion)
	if !ok {
		return true
	}
	return latest.Compare(current) > 0
}

// Progress 是下载进度回调，total 未知时为 -1。
type Progress func(received, total int64)

// Download 把 url 下载到 dest。dest 所在目录会自动创建。
func (c *Client) Download(ctx context.Context, url, dest string, progress Progress) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", params.UserAgent)

	resp, err := c.download.Do(req)
	if err != nil {
		return fmt.Errorf("下载更新失败：%w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return fmt.Errorf("下载更新失败：HTTP %s", resp.Status)
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0o700); err != nil {
		return err
	}

	f, err := os.OpenFile(dest, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	var w io.Writer = f
	if progress != nil {
		w = &progressWriter{w: f, total: resp.ContentLength, fn: progress}
	}
	if _, err := io.Copy(w, resp.Body); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}

type progressWriter struct {
	w     io.Writer
	total int64
	done  int64
	fn    Progress
	last  time.Time
}

func (p *progressWriter) Write(b []byte) (int, error) {
	n, err := p.w.Write(b)
	p.done += int64(n)
	if p.fn != nil {
		now := time.Now()
		if now.Sub(p.last) >= 100*time.Millisecond || (p.total > 0 && p.done >= p.total) || err != nil {
			p.last = now
			p.fn(p.done, p.total)
		}
	}
	return n, err
}

// FetchText 读取一个较小的文本文件，limit 为最大字节数。
func (c *Client) FetchText(ctx context.Context, url string, limit int64) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", params.UserAgent)

	resp, err := c.download.Do(req)
	if err != nil {
		return "", fmt.Errorf("下载校验文件失败：%w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return "", fmt.Errorf("下载校验文件失败：HTTP %s", resp.Status)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit))
	if err != nil {
		return "", err
	}
	return string(data), nil
}

// SHA256File 计算文件的 SHA256，返回小写十六进制字符串。
func SHA256File(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// VerifySHA256 校验文件的 SHA256。
func VerifySHA256(path, want string) error {
	got, err := SHA256File(path)
	if err != nil {
		return err
	}
	want = strings.ToLower(strings.TrimSpace(want))
	if got != want {
		return fmt.Errorf("SHA256 校验失败：期望 %s，实际 %s", want, got)
	}
	return nil
}

var (
	checksumLine = regexp.MustCompile(`^([0-9a-fA-F]{64})\s+\*?(.+)$`)
	checksumBSD  = regexp.MustCompile(`(?i)^SHA256\s*\((.+)\)\s*=\s*([0-9a-fA-F]{64})$`)
	certutilHash = regexp.MustCompile(`^([0-9a-fA-F]{2}(?:\s+[0-9a-fA-F]{2}){31})$`)
	bareChecksum = regexp.MustCompile(`^[0-9a-fA-F]{64}$`)
)

// ParseChecksum 从 sha256sum / certutil / SHA256SUMS 等格式中取出指定文件的哈希。
// 只有一个哈希值时直接采用；有多个值时优先匹配 filename。
func ParseChecksum(text, filename string) (string, error) {
	var hashes []string
	want := strings.ToLower(filepath.Base(filename))
	matched := ""
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(strings.TrimPrefix(line, "\ufeff"))
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if m := checksumBSD.FindStringSubmatch(line); m != nil {
			name := strings.ToLower(filepath.Base(strings.TrimSpace(m[1])))
			hash := strings.ToLower(m[2])
			hashes = append(hashes, hash)
			if name == want {
				matched = hash
			}
			continue
		}
		// certutil -hashfile 输出的是空格分隔的十六进制字节。
		if m := certutilHash.FindStringSubmatch(line); m != nil {
			hashes = append(hashes, strings.ToLower(strings.Join(strings.Fields(m[1]), "")))
			continue
		}
		if m := checksumLine.FindStringSubmatch(line); m != nil {
			name := strings.ToLower(filepath.Base(strings.TrimSpace(m[2])))
			hash := strings.ToLower(m[1])
			hashes = append(hashes, hash)
			if name == want {
				matched = hash
			}
			continue
		}
		if bareChecksum.MatchString(line) {
			hashes = append(hashes, strings.ToLower(line))
		}
	}
	if matched != "" {
		return matched, nil
	}
	if len(hashes) == 1 {
		return hashes[0], nil
	}
	if len(hashes) == 0 {
		return "", fmt.Errorf("校验文件里没有 SHA256 值")
	}
	return "", fmt.Errorf("校验文件里没有 %s 的 SHA256 值", filename)
}

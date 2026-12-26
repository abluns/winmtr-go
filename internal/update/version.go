package update

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/abluns/winmtr-go/internal/params"
)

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

// Package params 集中存放可调参数：窗口与界面、探测引擎的取值范围、更新与镜像、
// 归属地接口以及各处网络超时。实现细节（协议常量、正则、错误变量、主题色）留在
// 各自的包里。
package params

import (
	"slices"
	"strings"
	"time"
)

// 应用与界面。
const (
	// AppTitle 窗口标题。
	AppTitle = "WinMTR-Go"
	// AuthorURL 页脚作者外链，Link 点击后交给系统默认浏览器打开。
	AuthorURL = "https://www.aimole.cn"
	// TechStack 页脚右侧的开发技术栈标注。
	TechStack = "采用 Go + MyGo 开发"

	// WinWidth / WinHeight 窗口默认尺寸（dp）。宽度需容下表格最小列宽
	// （632 固定列 + 主机名 120）加卡片左右外边距与 1px 描边，否则一打开
	// 结果区就出现横向滚动条；最小尺寸锁在默认窗口大小。
	WinWidth  = 800
	WinHeight = 560
	// TitleBarHeight 标题栏高度（dp）；原生隐藏标题栏下由系统窗口按钮填充，
	// 自绘区据此对齐，与系统按钮同一条基线。
	TitleBarHeight = 48

	// MaxQueryHistory 查询历史下拉最多保留的记录条数，超出淘汰最旧。
	MaxQueryHistory = 10
)

// AppVersion 当前版本号；发布构建经
// -X github.com/abluns/winmtr-go/internal/params.AppVersion 注入。
var AppVersion = "0.2.7"

// 探测引擎：取值范围与默认值。选项对话框校验、配置文件回填、引擎收敛三处共用
// 同一组边界，避免调上限时漏改一处导致「能存不能读」。
const (
	// MaxHops 单次探测的最大跳数，同 WinMTR；也是「列表中的最大主机数」的上限。
	MaxHops = 30

	MinIntervalMS   = 100   // 探测间隔下限（毫秒）
	MaxIntervalMS   = 10000 // 探测间隔上限（毫秒）
	MinIntervalSec  = MinIntervalMS / 1000.0
	MaxIntervalSec  = MaxIntervalMS / 1000.0
	IntervalStepSec = 0.001 // 输入框步长：与引擎的毫秒精度一致
	MinSize         = 1     // Ping 大小下限（字节）
	MaxSize         = 1024  // Ping 大小上限（字节）

	DefaultIntervalMS = 1000 // 与 WinMTR 默认值一致
	DefaultSize       = 64
	DefaultResolve    = true

	ProbeTimeout     = time.Second // 单个探测包超时
	DNSLookupTimeout = 5 * time.Second
)

// 更新检查与下载。
const (
	Repo      = "abluns/winmtr-go" // 发行版仓库
	UserAgent = "winmtr-go-updater/1.0"

	GitHubAPI      = "https://api.github.com"
	GitCodeAPI     = "https://api.gitcode.com/api/v5"
	GitHubTokenEnv = "GITHUB_TOKEN" // 访问令牌所在的环境变量，留空表示不需要

	// UpdateCheckCooldown 两次手动检查更新的最小间隔，防止连点或脚本频繁请求
	// 触发接口限流（429）。
	UpdateCheckCooldown = 30 * time.Second
	// UpdateCheckTimeout 单次检查发行版的总时限（含镜像回退）。
	UpdateCheckTimeout = 20 * time.Second

	UpdateAPITimeout      = 20 * time.Second // 查询发行版信息
	UpdateDownloadTimeout = 30 * time.Minute // 下载新版程序与校验文件
)

// 镜像回退。
const (
	// MirrorTimeout 是每个地址的等待上限：连接、TLS 握手与响应头合计。
	MirrorTimeout = 5 * time.Second
)

// defaultMirrors 是配置里没有写镜像时使用的镜像前缀，按顺序尝试。
// ghfast.top 下载快但不代理 api.github.com（返回 403），查发行版要靠第二个。
var defaultMirrors = []string{"https://ghfast.top/", "https://gh-proxy.com/"}

// DefaultMirrors 返回默认镜像列表的副本：调用方可以随意改写自己那一份。
func DefaultMirrors() []string { return slices.Clone(defaultMirrors) }

// githubHostSuffixes 是属于 GitHub 的主机后缀。
var githubHostSuffixes = []string{"github.com", "githubusercontent.com"}

// IsGitHubHost 判断主机是否属于 GitHub：发行版页与附件在 github.com，附件实际由
// githubusercontent.com 的存储提供，api.github.com 用来查发行版。
func IsGitHubHost(host string) bool {
	host = strings.ToLower(host)
	for _, suffix := range githubHostSuffixes {
		if host == suffix || strings.HasSuffix(host, "."+suffix) {
			return true
		}
	}
	return false
}

// 归属地查询。
const (
	// GeoAPIURL 归属地查询接口（AI摩尔，https://www.aimole.cn/docs）：
	// GET /api/v1/ip?q=<IPv4>，鉴权走请求头 Authorization: Bearer <KEY>（文档
	// 明确仅支持请求头，不支持 URL 参数）。
	GeoAPIURL  = "https://www.aimole.cn/api/v1/ip"
	GeoTimeout = 10 * time.Second
)

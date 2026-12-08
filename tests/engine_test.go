//go:build windows

// 探测引擎黑盒回归：经 InjectProbe/InjectMiss/BeginRun 测试接缝构造真实
// 网络里难以稳定复现的场景，全程不发探测包。
package tests

import (
	"net"
	"testing"
	"time"

	"github.com/abluns/winmtr-go/internal/engine"
	"github.com/abluns/winmtr-go/internal/params"
)

// noResolve 关掉反向 DNS：测试注入的是文档保留地址，不该发起真实解析
func noResolve(e *engine.Engine) {
	c := engine.DefaultConfig()
	c.Resolve = false
	e.SetConfig(c)
}

// TestPathChangeResetsHopStats 路径变化时该跳统计重置，本次回包就是新路径
// 第一个样本：sent 必须为 1，不能出现「发送 0 / 接收 1」。
func TestPathChangeResetsHopStats(t *testing.T) {
	e := engine.NewEngine()
	noResolve(e)
	id := e.BeginRun()

	e.InjectProbe(id, 1, net.IPv4(192, 0, 2, 2).To4(), 2*time.Millisecond)
	e.InjectProbe(id, 1, net.IPv4(198, 51, 100, 1).To4(), 3*time.Millisecond)

	rows := e.Snapshot()
	if len(rows) != 1 {
		t.Fatalf("第 1 跳应只有一行统计，得到 %d 行", len(rows))
	}
	r := rows[0]
	if r.Sent != 1 || r.Recv != 1 {
		t.Fatalf("路径切换后统计未重置：sent=%d recv=%d，期望 1/1", r.Sent, r.Recv)
	}
	if r.IP != "198.51.100.1" {
		t.Fatalf("路径切换后 IP = %s，期望 198.51.100.1", r.IP)
	}
	if r.Best != "3" || r.Last != "3" {
		t.Fatalf("路径切换后时延样本未重置：best=%q last=%q", r.Best, r.Last)
	}
}

// TestStaleRunDiscarded 上一轮 worker 的迟到回写必须被 runID 校验丢弃，
// 不能污染新一轮统计。
func TestStaleRunDiscarded(t *testing.T) {
	e := engine.NewEngine()
	noResolve(e)
	old := e.BeginRun()
	e.BeginRun() // 模拟新一轮 Start

	e.InjectProbe(old, 1, net.IPv4(192, 0, 2, 9).To4(), time.Millisecond)
	e.InjectMiss(old, 1, "超时")

	if rows := e.Snapshot(); len(rows) != 0 {
		t.Fatalf("上一轮回写污染了新一轮统计：%+v", rows)
	}
}

// TestUnresponsiveHopKept 无回应的跳必须和有回应的跳共存于同一张表里：
// 它是路径上的真实节点，不能被过滤掉，也不能因为后面的跳有数据就被截断。
func TestUnresponsiveHopKept(t *testing.T) {
	e := engine.NewEngine()
	noResolve(e)
	id := e.BeginRun()

	e.InjectProbe(id, 1, net.IPv4(192, 0, 2, 1).To4(), time.Millisecond)
	e.InjectMiss(id, 2, "") // 超时：界面显示「主机没有响应」
	e.InjectProbe(id, 3, net.IPv4(192, 0, 2, 3).To4(), 3*time.Millisecond)

	rows := e.Snapshot()
	if len(rows) != 3 {
		t.Fatalf("无回应跳被过滤或截断：得到 %d 行，期望 3 行：%+v", len(rows), rows)
	}
	for i, r := range rows {
		if r.No != i+1 {
			t.Fatalf("第 %d 行的序号为 %d，跳号被重排", i+1, r.No)
		}
	}
	miss := rows[1]
	if miss.IP != "" || miss.Sent != 1 || miss.Recv != 0 || miss.Loss != 100 {
		t.Fatalf("无回应跳统计不对：%+v", miss)
	}
	if rows[2].Recv != 1 || rows[2].Last != "3" {
		t.Fatalf("无回应跳之后的跳数据丢失：%+v", rows[2])
	}
}

// TestMaxRowsCappedToHops 最大主机数超过 30 跳没有意义，配置按 MaxHops 收敛，
// 避免界面显示 128 实际只有 30 行。
func TestMaxRowsCappedToHops(t *testing.T) {
	e := engine.NewEngine()
	e.SetConfig(engine.Config{IntervalMS: 1000, Size: 64, MaxRows: 128, Resolve: true})
	if got := e.GetConfig().MaxRows; got != params.MaxHops {
		t.Fatalf("MaxRows = %d，期望收敛到 %d", got, params.MaxHops)
	}
	e.SetConfig(engine.Config{IntervalMS: 1000, Size: 64, MaxRows: 0, Resolve: true})
	if got := e.GetConfig().MaxRows; got != 1 {
		t.Fatalf("MaxRows = %d，期望下限 1", got)
	}
}

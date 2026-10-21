//go:build windows

package main

import (
	"net"
	"testing"
	"time"
)

// TestRecordPathChangeKeepsSentRecvConsistent 路径变化时该跳统计重置，本次回包
// 就是新路径第一个样本：sent 必须为 1，不能出现「发送 0 / 接收 1」。
func TestRecordPathChangeKeepsSentRecvConsistent(t *testing.T) {
	e := NewEngine()
	c := DefaultConfig()
	c.Resolve = false // 不触发反向 DNS
	e.SetConfig(c)
	e.mu.Lock()
	id := e.runID
	e.mu.Unlock()

	e.record(id, 1, net.IPv4(192, 0, 2, 2).To4(), 2*time.Millisecond)
	e.record(id, 1, net.IPv4(198, 51, 100, 1).To4(), 3*time.Millisecond)

	e.mu.Lock()
	h := e.hops[0]
	e.mu.Unlock()
	if h == nil {
		t.Fatal("第 1 跳无统计")
	}
	if h.sent != 1 || h.recv != 1 {
		t.Fatalf("路径切换后统计未重置：sent=%d recv=%d，期望 1/1", h.sent, h.recv)
	}
	if got, want := h.ip.String(), "198.51.100.1"; got != want {
		t.Fatalf("路径切换后 IP = %s，期望 %s", got, want)
	}
	if h.best != 3*time.Millisecond || h.last != 3*time.Millisecond {
		t.Fatalf("路径切换后时延样本未重置：best=%v last=%v", h.best, h.last)
	}
}

// TestRecordFromOldRunDiscarded 上一轮 worker 的迟到回写必须被 runID 校验丢弃，
// 不能污染新一轮统计。
func TestRecordFromOldRunDiscarded(t *testing.T) {
	e := NewEngine()
	c := DefaultConfig()
	c.Resolve = false
	e.SetConfig(c)
	e.mu.Lock()
	old := e.runID
	e.runID++ // 模拟新一轮 Start
	e.mu.Unlock()

	e.record(old, 1, net.IPv4(192, 0, 2, 9).To4(), time.Millisecond)
	e.recordFail(old, 1, "超时")

	e.mu.Lock()
	h := e.hops[0]
	e.mu.Unlock()
	if h != nil {
		t.Fatalf("上一轮回写污染了新一轮统计：sent=%d recv=%d", h.sent, h.recv)
	}
}

// TestMaxRowsCappedToHops 最大主机数超过 30 跳没有意义，配置与运行参数都按
// maxHops 收敛，避免界面显示 128 实际只有 30 行。
func TestMaxRowsCappedToHops(t *testing.T) {
	c := Config{IntervalMS: 1000, Size: 64, MaxRows: 128, Resolve: true}.sanitize()
	if c.MaxRows != maxHops {
		t.Fatalf("MaxRows = %d，期望收敛到 %d", c.MaxRows, maxHops)
	}
	e := NewEngine()
	e.SetConfig(Config{IntervalMS: 1000, Size: 64, MaxRows: 0, Resolve: true})
	if got := e.GetConfig().MaxRows; got != 1 {
		t.Fatalf("MaxRows = %d，期望下限 1", got)
	}
}

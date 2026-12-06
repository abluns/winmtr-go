//go:build windows

// 测试接缝：真实网络下难以稳定复现的场景（路径变化、迟到回写、轮次推进）
// 由 tests/ 黑盒回归经这三个方法注入，实现与 record/recordFail 一致。
package engine

import (
	"net"
	"time"
)

// BeginRun 推进一轮探测（模拟 Start 的 runID 自增），返回本轮的轮次 ID。
// 旧轮次 ID 的注入会在下一轮被丢弃，与真实 Stop/Start 行为一致。
func (e *Engine) BeginRun() uint64 {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.runID++
	return e.runID
}

// InjectProbe 注入一次有效回应（同 worker 收到 Echo / TTL Exceeded）。
// id 不是当前轮次时整条丢弃。
func (e *Engine) InjectProbe(id uint64, ttl int, ip net.IP, rtt time.Duration) {
	e.record(id, ttl, append(net.IP(nil), ip...), rtt)
}

// InjectMiss 注入一次无回应的探测（超时/不可达），只计发送不计接收。
// id 不是当前轮次时整条丢弃。
func (e *Engine) InjectMiss(id uint64, ttl int, errText string) {
	e.recordFail(id, ttl, errText)
}

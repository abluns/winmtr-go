//go:build windows

package main

import (
	"fmt"
	"net"
	"strings"
	"syscall"
)

// runCLI 命令行验证模式：单轮 traceroute，逐跳实时输出
func runCLI(host string) error {
	dest, err := resolveIPv4(host)
	if err != nil {
		return err
	}
	pr, err := newProber()
	if err != nil {
		return err
	}
	defer pr.close()

	fmt.Printf("跟踪 %s (%s)，最多 %d 跳：\n\n", extractHost(host), dest, maxHops)
	payload := pingPayload(DefaultConfig().Size)
	for ttl := 1; ttl <= maxHops; ttl++ {
		reply := pr.probe(ttl, dest, payload, probeTimeout)
		if !reply.ok {
			fmt.Printf("%3d  主机没有响应\n", ttl)
			continue
		}
		name := reply.from.String()
		if names, err := net.LookupAddr(reply.from.String()); err == nil && len(names) > 0 {
			name = strings.TrimSuffix(names[0], ".") + " (" + reply.from.String() + ")"
		}
		note := ""
		if !reply.echo {
			if s := statusText(reply.status); s != "" {
				note = "  " + s
			}
		}
		fmt.Printf("%3d  %-52s %5d ms%s\n", ttl, name, reply.rtt.Milliseconds(), note)
		if reply.echo {
			break
		}
	}
	return nil
}

func setConsoleUTF8() {
	proc := syscall.NewLazyDLL("kernel32.dll").NewProc("SetConsoleOutputCP")
	_, _, _ = proc.Call(65001)
}

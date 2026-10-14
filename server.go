//go:build windows

package main

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
)

//go:embed static/index.html
var indexHTML []byte

//go:embed icon.ico
var iconIco []byte

func startServer(engine *Engine) (string, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", fmt.Errorf("本地端口监听失败: %w", err)
	}
	mux := http.NewServeMux()

	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write(indexHTML)
	})

	// 应用图标：页面标题栏 LOGO 与 favicon 共用同一数据源
	mux.HandleFunc("/favicon.ico", serveIcon)
	mux.HandleFunc("/icon.ico", serveIcon)

	mux.HandleFunc("/api/state", func(w http.ResponseWriter, r *http.Request) {
		target, dest, probes := engine.Status()
		writeJSON(w, map[string]any{
			"running": engine.Running(),
			"target":  target,
			"dest":    dest,
			"probes":  probes,
			"rows":    engine.Snapshot(),
		})
	})

	mux.HandleFunc("/api/start", func(w http.ResponseWriter, r *http.Request) {
		if !requirePost(w, r) {
			return
		}
		var req struct {
			Host string `json:"host"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Host == "" {
			writeErr(w, http.StatusBadRequest, "请输入目标主机")
			return
		}
		if err := engine.Start(req.Host); err != nil {
			if errors.Is(err, errRunning) {
				writeErr(w, http.StatusConflict, err.Error())
				return
			}
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		writeOK(w)
	})

	mux.HandleFunc("/api/stop", func(w http.ResponseWriter, r *http.Request) {
		if !requirePost(w, r) {
			return
		}
		engine.Stop()
		writeOK(w)
	})

	mux.HandleFunc("/api/config", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			writeJSON(w, engine.GetConfig())
		case http.MethodPost:
			var cfg Config
			if err := json.NewDecoder(r.Body).Decode(&cfg); err != nil {
				writeErr(w, http.StatusBadRequest, "选项格式错误")
				return
			}
			engine.SetConfig(cfg)
			writeJSON(w, engine.GetConfig())
		default:
			writeErr(w, http.StatusMethodNotAllowed, "不支持的请求方法")
		}
	})

	mux.HandleFunc("/api/reset", func(w http.ResponseWriter, r *http.Request) {
		if !requirePost(w, r) {
			return
		}
		engine.Reset()
		writeOK(w)
	})

	go func() { _ = http.Serve(ln, mux) }()
	return "http://" + ln.Addr().String(), nil
}

// serveIcon 输出嵌入的 icon.ico
func serveIcon(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "image/x-icon")
	_, _ = w.Write(iconIco)
}

// requirePost 校验请求方法；非 POST 时写入 405 信封响应并返回 false
func requirePost(w http.ResponseWriter, r *http.Request) bool {
	if r.Method == http.MethodPost {
		return true
	}
	w.Header().Set("Allow", http.MethodPost)
	writeErr(w, http.StatusMethodNotAllowed, "不支持的请求方法")
	return false
}

func writeJSON(w http.ResponseWriter, data any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"code": 200, "message": "操作成功", "data": data})
}

func writeOK(w http.ResponseWriter) { writeJSON(w, nil) }

func writeErr(w http.ResponseWriter, code int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(map[string]any{"code": code, "message": msg, "data": nil})
}

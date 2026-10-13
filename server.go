//go:build windows

package main

import (
	_ "embed"
	"encoding/json"
	"errors"
	"net"
	"net/http"
)

//go:embed static/index.html
var indexHTML []byte

func startServer(engine *Engine) (string, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", errors.New("本地端口监听失败: " + err.Error())
	}
	mux := http.NewServeMux()

	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write(indexHTML)
	})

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
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		var req struct {
			Host string `json:"host"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Host == "" {
			writeErr(w, "请输入目标主机")
			return
		}
		if err := engine.Start(req.Host); err != nil {
			writeErr(w, err.Error())
			return
		}
		writeOK(w)
	})

	mux.HandleFunc("/api/stop", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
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
				writeErr(w, "选项格式错误")
				return
			}
			engine.SetConfig(cfg)
			writeJSON(w, engine.GetConfig())
		default:
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		}
	})

	mux.HandleFunc("/api/reset", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		engine.Reset()
		writeOK(w)
	})

	go func() { _ = http.Serve(ln, mux) }()
	return "http://" + ln.Addr().String(), nil
}

func writeJSON(w http.ResponseWriter, data any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"code": 200, "message": "操作成功", "data": data})
}

func writeOK(w http.ResponseWriter) { writeJSON(w, nil) }

func writeErr(w http.ResponseWriter, msg string) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"code": 400, "message": msg, "data": nil})
}

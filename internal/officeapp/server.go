package officeapp

import (
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"officeonline/internal/webui"
)

type App struct {
	store              *settingsStore
	relay              *relayClient
	history            *historyStore
	downloadListenIPv6 bool
}

type gatewayUser struct {
	UID      string `json:"uid"`
	Username string `json:"username"`
	IsAdmin  bool   `json:"isAdmin"`
}

func Run() error {
	store, err := loadSettingsStore()
	if err != nil {
		return err
	}
	app := &App{store: store, relay: newRelayClient(store), history: newHistoryStore(store.dataDir)}

	go app.watchSettings()

	cfg := store.Get()
	app.downloadListenIPv6 = cfg.ListenIPv6
	downloadLns, err := listenDownload(cfg.DownloadPort, cfg.ListenIPv6)
	if err != nil {
		return err
	}
	downloadMux := app.downloadMux()
	for _, ln := range downloadLns {
		ln := ln
		go func() {
			log.Printf("download server listening on %s", ln.Addr())
			if err := http.Serve(ln, downloadMux); err != nil {
				log.Printf("download server stopped: %v", err)
			}
		}()
	}

	uiHandler := app.uiMux()
	if dev := strings.TrimSpace(os.Getenv("OFFICEONLINE_DEV_HTTP")); dev != "" {
		go func() {
			log.Printf("dev ui listening on %s", dev)
			if err := http.ListenAndServe(dev, uiHandler); err != nil {
				log.Printf("dev ui stopped: %v", err)
			}
		}()
	}

	if err := os.MkdirAll(filepath.Dir(store.sockPath), 0o755); err != nil {
		return err
	}
	_ = os.Remove(store.sockPath)
	ln, err := net.Listen("unix", store.sockPath)
	if err != nil {
		if os.Getenv("OFFICEONLINE_DEV_HTTP") != "" {
			log.Printf("unix socket unavailable, staying in dev http mode: %v", err)
			select {}
		}
		return fmt.Errorf("无法监听统一网关 socket: %w", err)
	}
	_ = os.Chmod(store.sockPath, 0o666)
	log.Printf("gateway socket listening on %s", store.sockPath)
	return http.Serve(ln, uiHandler)
}

func (a *App) watchSettings() {
	var last time.Time
	for {
		info, err := os.Stat(a.store.path)
		if err == nil && info.ModTime().After(last) {
			if !last.IsZero() {
				a.store.Reload()
			}
			last = info.ModTime()
		}
		time.Sleep(2 * time.Second)
	}
}

func (a *App) uiMux() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/", a.handleUI)
	return mux
}

func (a *App) handleUI(w http.ResponseWriter, r *http.Request) {
	p := stripGatewayPrefix(r.URL.Path)
	switch {
	case p == "/api/me":
		a.handleMe(w, r)
	case p == "/api/status":
		a.handleStatus(w, r)
	case p == "/api/settings" && r.Method == http.MethodGet:
		a.handleGetSettings(w, r)
	case p == "/api/settings" && r.Method == http.MethodPost:
		a.handleSaveSettings(w, r)
	case p == "/api/preview" && r.Method == http.MethodPost:
		a.handlePreview(w, r)
	case p == "/api/history" && r.Method == http.MethodGet:
		a.handleHistory(w, r)
	case p == "/api/history" && r.Method == http.MethodDelete:
		a.handleClearHistory(w, r)
	case p == "/api/diagnose":
		a.handleDiagnose(w, r)
	case strings.HasPrefix(p, "/assets/"):
		a.serveStatic(w, r, p)
	default:
		a.serveStatic(w, r, "/index.html")
	}
}

func stripGatewayPrefix(p string) string {
	if p == gatewayPrefix {
		return "/"
	}
	if strings.HasPrefix(p, gatewayPrefix+"/") {
		return strings.TrimPrefix(p, gatewayPrefix)
	}
	if p == "" {
		return "/"
	}
	return p
}

func (a *App) serveStatic(w http.ResponseWriter, r *http.Request, p string) {
	if p == "/" {
		p = "/index.html"
	}
	name := "static" + path.Clean("/"+strings.TrimPrefix(p, "/"))
	data, err := fs.ReadFile(webui.FS, name)
	if err != nil {
		data, err = fs.ReadFile(webui.FS, "static/index.html")
		if err != nil {
			http.NotFound(w, r)
			return
		}
		name = "static/index.html"
	}
	switch {
	case strings.HasSuffix(name, ".css"):
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
	case strings.HasSuffix(name, ".js"):
		w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
	case strings.HasSuffix(name, ".html"):
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
	case strings.HasSuffix(name, ".png"):
		w.Header().Set("Content-Type", "image/png")
	}
	w.Header().Set("Cache-Control", "no-cache")
	_, _ = w.Write(data)
}

func currentUser(r *http.Request) (gatewayUser, error) {
	uid := strings.TrimSpace(r.Header.Get("X-Trim-Userid"))
	if uid == "" {
		if os.Getenv("OFFICEONLINE_DEV_HTTP") != "" {
			return gatewayUser{UID: "1000", Username: "dev", IsAdmin: true}, nil
		}
		return gatewayUser{}, fmt.Errorf("未登录或未通过统一网关访问")
	}
	return gatewayUser{
		UID:      uid,
		Username: strings.TrimSpace(r.Header.Get("X-Trim-Username")),
		IsAdmin:  strings.EqualFold(strings.TrimSpace(r.Header.Get("X-Trim-Isadmin")), "true"),
	}, nil
}

func (a *App) handleMe(w http.ResponseWriter, r *http.Request) {
	user, err := currentUser(r)
	if err != nil {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, user)
}

func (a *App) handleStatus(w http.ResponseWriter, r *http.Request) {
	if _, err := currentUser(r); err != nil {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"error": err.Error()})
		return
	}
	cfg := a.store.Get()
	online, lastErr := false, ""
	if cfg.Mode == "relay" {
		online, lastErr = a.relay.Check()
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"mode":          cfg.Mode,
		"publicBaseUrl": cfg.PublicBaseURL,
		"downloadPort":  cfg.DownloadPort,
		"listenIPv6":    cfg.ListenIPv6,
		"relayUrl":      cfg.RelayURL,
		"relayOnline":   online,
		"relayError":    lastErr,
		"deviceId":      cfg.DeviceID,
		"hasRelayToken": cfg.RelayToken != "",
	})
}

func (a *App) handleGetSettings(w http.ResponseWriter, r *http.Request) {
	user, err := currentUser(r)
	if err != nil {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"error": err.Error()})
		return
	}
	if !user.IsAdmin {
		writeJSON(w, http.StatusForbidden, map[string]any{"error": "仅管理员可查看完整设置"})
		return
	}
	writeJSON(w, http.StatusOK, a.store.Get())
}

func (a *App) handleSaveSettings(w http.ResponseWriter, r *http.Request) {
	user, err := currentUser(r)
	if err != nil {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"error": err.Error()})
		return
	}
	if !user.IsAdmin {
		writeJSON(w, http.StatusForbidden, map[string]any{"error": "仅管理员可修改设置"})
		return
	}
	var next Settings
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&next); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "设置格式无效"})
		return
	}
	current := a.store.Get()
	if next.DownloadPort == 0 {
		next.DownloadPort = current.DownloadPort
	}
	if next.DownloadPort != current.DownloadPort {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "下载端口请在应用设置向导中修改，保存后重启应用生效"})
		return
	}
	if err := a.store.Save(next); err != nil {
		log.Printf("save settings failed: %v", err)
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "保存设置失败: " + err.Error()})
		return
	}
	saved := a.store.Get()
	restartRequired := saved.ListenIPv6 != a.downloadListenIPv6
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "settings": saved, "restartRequired": restartRequired})
}

func (a *App) handlePreview(w http.ResponseWriter, r *http.Request) {
	user, err := currentUser(r)
	if err != nil {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"error": err.Error()})
		return
	}
	var req struct {
		Path string `json:"path"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "请求无效"})
		return
	}
	filePath, err := sanitizeUserPath(req.Path)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	if err := checkUserReadable(user.UID, filePath); err != nil {
		writeJSON(w, http.StatusForbidden, map[string]any{"error": err.Error()})
		return
	}
	info, err := inspectOfficeFile(filePath)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}

	cfg := a.store.Get()
	fileURL, warn, err := a.buildPublicFileURL(cfg, user.UID, filePath, path.Base(filePath), info.Size())
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	embedURL := "https://view.officeapps.live.com/op/embed.aspx?src=" + url.QueryEscape(fileURL)
	viewURL := "https://view.officeapps.live.com/op/view.aspx?src=" + url.QueryEscape(fileURL)
	displayPath := convertDisplayPath(filePath)
	a.history.Add(user.UID, filePath, displayPath)
	writeJSON(w, http.StatusOK, map[string]any{
		"name":        path.Base(filePath),
		"size":        info.Size(),
		"displayPath": displayPath,
		"mode":        cfg.Mode,
		"fileUrl":     fileURL,
		"embedUrl":    embedURL,
		"viewUrl":     viewURL,
		"warning":     warn,
	})
}

func (a *App) buildPublicFileURL(cfg Settings, uid, filePath, name string, size int64) (string, string, error) {
	token, err := signTicket(a.store.secret, ticketPayload{
		Path: filePath,
		Name: name,
		UID:  uid,
	})
	if err != nil {
		return "", "", fmt.Errorf("无法生成预览凭证")
	}
	escapedName := url.PathEscape(safeDownloadName(name))
	if cfg.Mode == "relay" {
		if cfg.RelayURL == "" || cfg.RelayToken == "" {
			return "", "", fmt.Errorf("中继模式尚未配置完成，请管理员填写中继地址")
		}
		if size > maxRelayFileBytes {
			return "", "", fmt.Errorf("中继模式暂不支持超过 200MB 的文件")
		}
		fileKey, err := a.relay.PushFile(cfg, token, filePath, name)
		if err != nil {
			return "", "", err
		}
		return cfg.RelayURL + "/d/" + url.PathEscape(cfg.DeviceID) + "/" + token + "/" + url.PathEscape(fileKey) + "/" + escapedName, "", nil
	}
	if cfg.PublicBaseURL == "" {
		return "", "", fmt.Errorf("公网直连模式需要填写 NAS 公网访问地址，例如 http://your-domain.com:%d", cfg.DownloadPort)
	}
	warn := ""
	if host := hostnameOf(cfg.PublicBaseURL); host != "" && net.ParseIP(host) != nil {
		warn = "微软 Office Online 通常要求文档地址使用域名，不建议直接使用 IP。"
	}
	return cfg.PublicBaseURL + "/d/" + token + "/" + escapedName, warn, nil
}

func hostnameOf(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return u.Hostname()
}

func (a *App) handleHistory(w http.ResponseWriter, r *http.Request) {
	user, err := currentUser(r)
	if err != nil {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": a.history.List(user.UID)})
}

func (a *App) handleClearHistory(w http.ResponseWriter, r *http.Request) {
	user, err := currentUser(r)
	if err != nil {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"error": err.Error()})
		return
	}
	a.history.Clear(user.UID)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (a *App) handleDiagnose(w http.ResponseWriter, r *http.Request) {
	user, err := currentUser(r)
	if err != nil {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"error": err.Error()})
		return
	}
	if !user.IsAdmin {
		writeJSON(w, http.StatusForbidden, map[string]any{"error": "仅管理员可执行检测"})
		return
	}
	cfg := a.store.Get()
	result := map[string]any{
		"mode":              cfg.Mode,
		"downloadPort":      cfg.DownloadPort,
		"listenIPv6":        cfg.ListenIPv6,
		"listenIPv6Active":  a.downloadListenIPv6,
		"ipv6ListenDefault": "关闭",
	}
	conn, err := net.DialTimeout("tcp", "127.0.0.1:"+strconv.Itoa(cfg.DownloadPort), 2*time.Second)
	if err != nil {
		result["localDownload"] = "下载端口未监听"
	} else {
		_ = conn.Close()
		result["localDownload"] = "下载端口正常"
	}
	if cfg.Mode == "relay" {
		online, lastErr := a.relay.Check()
		result["relayOnline"] = online
		result["relayError"] = lastErr
		if cfg.RelayURL != "" {
			resp, err := http.Get(cfg.RelayURL + "/health")
			if err != nil {
				result["relayHealth"] = err.Error()
			} else {
				_ = resp.Body.Close()
				result["relayHealth"] = resp.Status
			}
		}
	} else {
		result["publicBaseUrl"] = cfg.PublicBaseURL
		if cfg.PublicBaseURL == "" {
			result["publicCheck"] = "尚未填写公网访问地址"
		} else {
			result["publicCheck"] = "请确认路由器已将公网端口映射到 NAS 的 " + strconv.Itoa(cfg.DownloadPort) + "，且微软服务器能访问该地址"
		}
	}
	writeJSON(w, http.StatusOK, result)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

package officeapp

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
)

const (
	appName           = "officeonline"
	gatewayPrefix     = "/app/officeonline"
	defaultPort       = 18081
	defaultRelayURL   = "https://msoffice.hwxbox.cn"
	defaultRelayToken = "11a462afb2281b4e9b77c3fe700876efe94066d0fc407f3a"
	ticketTTLSeconds  = 15 * 60
)

type Settings struct {
	Mode          string `json:"mode"`
	PublicBaseURL string `json:"publicBaseUrl"`
	DownloadPort  int    `json:"downloadPort"`
	ListenIPv6    bool   `json:"listenIPv6"`
	RelayURL      string `json:"relayUrl"`
	RelayToken    string `json:"relayToken"`
	DeviceID      string `json:"deviceId"`
}

type settingsStore struct {
	mu       sync.RWMutex
	path     string
	secret   []byte
	current  Settings
	dataDir  string
	etcDir   string
	destDir  string
	sockPath string
}

func envOr(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func loadSettingsStore() (*settingsStore, error) {
	dest := envOr("TRIM_APPDEST", ".")
	etc := envOr("TRIM_PKGETC", filepath.Join(dest, "etc"))
	data := envOr("TRIM_PKGVAR", filepath.Join(dest, "var"))
	if err := os.MkdirAll(etc, 0o755); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(data, 0o755); err != nil {
		return nil, err
	}

	store := &settingsStore{
		path:     filepath.Join(etc, "settings.json"),
		dataDir:  data,
		etcDir:   etc,
		destDir:  dest,
		sockPath: filepath.Join(dest, "app.sock"),
	}
	if err := store.loadOrInit(); err != nil {
		return nil, err
	}
	secret, err := loadOrCreateSecret(filepath.Join(data, "ticket.secret"))
	if err != nil {
		return nil, err
	}
	store.secret = secret
	return store, nil
}

func (s *settingsStore) loadOrInit() error {
	s.mu.Lock()
	defer s.mu.Unlock()

	cfg := defaultSettings()
	if raw, err := os.ReadFile(s.path); err == nil {
		_ = json.Unmarshal(raw, &cfg)
	}
	// 向导值由 config_callback 写入 settings.json；启动时不再用环境变量覆盖，
	// 否则页面内保存的设置会在重启后被还原。
	normalizeSettings(&cfg)
	s.current = cfg
	if err := writeJSONFile(s.path, cfg); err != nil {
		log.Printf("warning: cannot persist settings to %s: %v", s.path, err)
	}
	return nil
}

func defaultSettings() Settings {
	port := defaultPort
	if v := strings.TrimSpace(os.Getenv("TRIM_SERVICE_PORT")); v != "" {
		if n, err := strconv.Atoi(strings.Split(v, ",")[0]); err == nil && n > 0 {
			port = n
		}
	}
	return Settings{
		Mode:         "direct",
		DownloadPort: port,
		ListenIPv6:   false,
		RelayURL:     defaultRelayURL,
		RelayToken:   defaultRelayToken,
		DeviceID:     newDeviceID(),
	}
}

func applyWizardOverrides(cfg *Settings) {
	if v := strings.TrimSpace(os.Getenv("wizard_mode")); v != "" {
		cfg.Mode = v
	}
	if v := strings.TrimSpace(os.Getenv("wizard_public_base_url")); v != "" {
		cfg.PublicBaseURL = v
	}
	if v := strings.TrimSpace(os.Getenv("wizard_port")); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			cfg.DownloadPort = n
		}
	}
	if v := strings.TrimSpace(os.Getenv("wizard_listen_ipv6")); v != "" {
		cfg.ListenIPv6 = parseWizardBool(v)
	}
	if v := strings.TrimSpace(os.Getenv("wizard_relay_url")); v != "" {
		cfg.RelayURL = v
	}
	if v := strings.TrimSpace(os.Getenv("wizard_relay_token")); v != "" {
		cfg.RelayToken = v
	}
}

func normalizeSettings(cfg *Settings) {
	cfg.Mode = strings.ToLower(strings.TrimSpace(cfg.Mode))
	if cfg.Mode != "relay" {
		cfg.Mode = "direct"
	}
	cfg.PublicBaseURL = strings.TrimRight(strings.TrimSpace(cfg.PublicBaseURL), "/")
	cfg.RelayURL = strings.TrimRight(strings.TrimSpace(cfg.RelayURL), "/")
	if cfg.RelayURL == "" {
		cfg.RelayURL = defaultRelayURL
	}
	cfg.RelayToken = strings.TrimSpace(cfg.RelayToken)
	if cfg.RelayToken == "" {
		cfg.RelayToken = defaultRelayToken
	}
	if cfg.DownloadPort <= 0 || cfg.DownloadPort > 65535 {
		cfg.DownloadPort = defaultPort
	}
	if cfg.DeviceID == "" {
		cfg.DeviceID = newDeviceID()
	}
}

func (s *settingsStore) Get() Settings {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.current
}

func (s *settingsStore) Save(next Settings) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if next.DeviceID == "" {
		next.DeviceID = s.current.DeviceID
	}
	next.RelayToken = strings.TrimSpace(next.RelayToken)
	if next.RelayToken == "" {
		next.RelayToken = s.current.RelayToken
	}
	normalizeSettings(&next)
	s.current = next
	return writeJSONFile(s.path, next)
}

func (s *settingsStore) Reload() {
	raw, err := os.ReadFile(s.path)
	if err != nil {
		return
	}
	var cfg Settings
	if json.Unmarshal(raw, &cfg) != nil {
		return
	}
	normalizeSettings(&cfg)
	s.mu.Lock()
	s.current = cfg
	s.mu.Unlock()
}

func loadOrCreateSecret(path string) ([]byte, error) {
	if raw, err := os.ReadFile(path); err == nil && len(raw) >= 32 {
		return raw, nil
	}
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return nil, err
	}
	if err := os.WriteFile(path, buf, 0o600); err != nil {
		return nil, err
	}
	return buf, nil
}

func parseWizardBool(raw string) bool {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}

func newDeviceID() string {
	buf := make([]byte, 8)
	_, _ = rand.Read(buf)
	return hex.EncodeToString(buf)
}

func writeJSONFile(path string, v any) error {
	raw, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o666); err != nil {
		return err
	}
	_ = os.Chmod(tmp, 0o666)
	return os.Rename(tmp, path)
}

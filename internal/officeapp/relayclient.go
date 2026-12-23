package officeapp

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"officeonline/internal/filecrypt"
)

const maxRelayFileBytes = 200 << 20

type relayClient struct {
	store   *settingsStore
	http    *http.Client
	upload  *http.Client
	stopCh  chan struct{}
	mu      sync.Mutex
	online  bool
	lastErr string
}

func newRelayClient(store *settingsStore) *relayClient {
	return &relayClient{
		store: store,
		http: &http.Client{
			Timeout: 10 * time.Second,
		},
		upload: &http.Client{
			Timeout: 10 * time.Minute,
		},
		stopCh: make(chan struct{}),
	}
}

func (c *relayClient) Status() (bool, string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.online, c.lastErr
}

func (c *relayClient) setStatus(online bool, errMsg string) {
	c.mu.Lock()
	c.online = online
	c.lastErr = errMsg
	c.mu.Unlock()
}

func (c *relayClient) Start() {
	go c.loop()
}

func (c *relayClient) loop() {
	for {
		select {
		case <-c.stopCh:
			return
		default:
		}
		cfg := c.store.Get()
		if cfg.Mode != "relay" {
			c.setStatus(false, "")
			time.Sleep(2 * time.Second)
			continue
		}
		if cfg.RelayURL == "" || cfg.RelayToken == "" {
			c.setStatus(false, "未配置中继地址或令牌")
			time.Sleep(3 * time.Second)
			continue
		}
		if err := c.ping(cfg); err != nil {
			c.setStatus(false, err.Error())
			time.Sleep(5 * time.Second)
			continue
		}
		c.setStatus(true, "")
		time.Sleep(15 * time.Second)
	}
}

func (c *relayClient) ping(cfg Settings) error {
	req, err := http.NewRequest(http.MethodPost, cfg.RelayURL+"/v1/agent/ping", nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+cfg.RelayToken)
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("连接中继失败: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		return fmt.Errorf("中继检测失败: %s", strings.TrimSpace(string(msg)))
	}
	return nil
}

func (c *relayClient) PushFile(cfg Settings, ticket, filePath, name string) (string, error) {
	file, err := os.Open(filePath)
	if err != nil {
		return "", fmt.Errorf("无法读取文件")
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return "", fmt.Errorf("无法读取文件信息")
	}
	if info.Size() <= 0 {
		return "", fmt.Errorf("不能预览空文件")
	}
	if info.Size() > maxRelayFileBytes {
		return "", fmt.Errorf("中继模式暂不支持超过 200MB 的文件")
	}

	key, err := filecrypt.NewKey()
	if err != nil {
		return "", fmt.Errorf("无法生成文件加密密钥")
	}
	tmp, err := os.CreateTemp("", "officeonline-*.enc")
	if err != nil {
		return "", fmt.Errorf("无法创建加密临时文件")
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)
	if err := filecrypt.Encrypt(tmp, file, key, info.Size()); err != nil {
		_ = tmp.Close()
		return "", fmt.Errorf("加密文件失败")
	}
	if _, err := tmp.Seek(0, io.SeekStart); err != nil {
		_ = tmp.Close()
		return "", fmt.Errorf("无法读取加密文件")
	}
	cipherInfo, err := tmp.Stat()
	if err != nil {
		_ = tmp.Close()
		return "", fmt.Errorf("无法读取加密文件信息")
	}

	req, err := http.NewRequest(http.MethodPost, cfg.RelayURL+"/v1/files", tmp)
	if err != nil {
		_ = tmp.Close()
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+cfg.RelayToken)
	req.Header.Set("Content-Type", mimeFor(name))
	req.Header.Set("X-File-Name", name)
	req.Header.Set("X-Device-Id", cfg.DeviceID)
	req.Header.Set("X-Ticket", ticket)
	req.Header.Set("X-Content-Encrypted", "1")
	req.ContentLength = cipherInfo.Size()

	resp, err := c.upload.Do(req)
	_ = tmp.Close()
	if err != nil {
		return "", fmt.Errorf("上传文件到中继失败: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		text := strings.TrimSpace(string(msg))
		if text == "" {
			text = resp.Status
		}
		return "", fmt.Errorf("中继拒绝接收文件: %s", text)
	}
	var result struct {
		OK bool `json:"ok"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil || !result.OK {
		return "", fmt.Errorf("中继未确认文件已暂存")
	}
	c.setStatus(true, "")
	return filecrypt.EncodeKey(key), nil
}

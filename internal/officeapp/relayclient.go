package officeapp

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"
)

type relayJob struct {
	ID       string `json:"id"`
	Ticket   string `json:"ticket"`
	Filename string `json:"filename"`
}

type relayClient struct {
	store  *settingsStore
	http   *http.Client
	stopCh chan struct{}
	mu     sync.Mutex
	online bool
	lastErr string
}

func newRelayClient(store *settingsStore) *relayClient {
	return &relayClient{
		store: store,
		http: &http.Client{
			Timeout: 70 * time.Second,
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
	backoff := time.Second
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
		if err := c.register(cfg); err != nil {
			c.setStatus(false, err.Error())
			time.Sleep(backoff)
			if backoff < 15*time.Second {
				backoff *= 2
			}
			continue
		}
		backoff = time.Second
		c.setStatus(true, "")
		if err := c.pollOnce(cfg); err != nil {
			c.setStatus(false, err.Error())
			time.Sleep(2 * time.Second)
		}
	}
}

func (c *relayClient) register(cfg Settings) error {
	body, _ := json.Marshal(map[string]string{
		"deviceId": cfg.DeviceID,
		"version":  envOr("TRIM_APPVER", "1.0.0"),
	})
	req, err := http.NewRequest(http.MethodPost, cfg.RelayURL+"/v1/agent/register", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+cfg.RelayToken)
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("连接中继失败: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		return fmt.Errorf("中继注册失败: %s", strings.TrimSpace(string(msg)))
	}
	return nil
}

func (c *relayClient) pollOnce(cfg Settings) error {
	u := cfg.RelayURL + "/v1/agent/poll?deviceId=" + url.QueryEscape(cfg.DeviceID)
	req, err := http.NewRequest(http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+cfg.RelayToken)
	client := &http.Client{Timeout: 35 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("中继轮询失败: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNoContent {
		return nil
	}
	if resp.StatusCode >= 300 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		return fmt.Errorf("中继轮询失败: %s", strings.TrimSpace(string(msg)))
	}
	var job relayJob
	if err := json.NewDecoder(resp.Body).Decode(&job); err != nil {
		return err
	}
	go c.serveJob(cfg, job)
	return nil
}

func (c *relayClient) serveJob(cfg Settings, job relayJob) {
	payload, ok := verifyTicket(c.store.secret, job.Ticket)
	if !ok {
		c.reportJobError(cfg, job.ID, "预览凭证无效或已过期")
		return
	}
	file, err := os.Open(payload.Path)
	if err != nil {
		c.reportJobError(cfg, job.ID, "无法读取文件")
		return
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		c.reportJobError(cfg, job.ID, "无法读取文件信息")
		return
	}

	req, err := http.NewRequest(http.MethodPost, cfg.RelayURL+"/v1/agent/jobs/"+url.PathEscape(job.ID)+"/body", file)
	if err != nil {
		c.reportJobError(cfg, job.ID, err.Error())
		return
	}
	req.Header.Set("Authorization", "Bearer "+cfg.RelayToken)
	req.Header.Set("Content-Type", mimeFor(payload.Name))
	req.Header.Set("X-File-Name", payload.Name)
	req.Header.Set("X-Device-Id", cfg.DeviceID)
	req.ContentLength = info.Size()
	resp, err := c.http.Do(req)
	if err != nil {
		log.Printf("relay upload failed: %v", err)
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		log.Printf("relay upload rejected: %s", strings.TrimSpace(string(msg)))
	}
}

func (c *relayClient) reportJobError(cfg Settings, jobID, message string) {
	body, _ := json.Marshal(map[string]string{"error": message})
	req, err := http.NewRequest(http.MethodPost, cfg.RelayURL+"/v1/agent/jobs/"+url.PathEscape(jobID)+"/error", bytes.NewReader(body))
	if err != nil {
		return
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+cfg.RelayToken)
	req.Header.Set("X-Device-Id", cfg.DeviceID)
	resp, err := c.http.Do(req)
	if err != nil {
		return
	}
	resp.Body.Close()
}

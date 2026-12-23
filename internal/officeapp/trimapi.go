package officeapp

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
)

const trimAPISocket = "/var/run/trim_open_gateway_apiscope.socket"

type trimResponse struct {
	ReqID string          `json:"reqId"`
	Code  int             `json:"code"`
	Msg   string          `json:"msg"`
	Data  json.RawMessage `json:"data"`
}

type aclItem struct {
	Path      string `json:"path"`
	Readable  bool   `json:"readable"`
	Writable  bool   `json:"writable"`
	Deletable bool   `json:"deletable"`
}

func trimAPIAvailable() bool {
	if strings.TrimSpace(os.Getenv("TRIM_API_TOKEN")) == "" {
		return false
	}
	_, err := os.Stat(trimAPISocket)
	return err == nil
}

func callTrimAPI(reqName string, data any) (json.RawMessage, error) {
	token := strings.TrimSpace(os.Getenv("TRIM_API_TOKEN"))
	if token == "" {
		return nil, fmt.Errorf("missing TRIM_API_TOKEN")
	}
	payload := map[string]any{
		"reqId":   strconv.FormatInt(time.Now().UnixNano(), 10),
		"req":     reqName,
		"appName": appName,
		"data":    data,
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}

	client := &http.Client{
		Timeout: 8 * time.Second,
		Transport: &http.Transport{
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				var d net.Dialer
				return d.DialContext(ctx, "unix", trimAPISocket)
			},
		},
	}
	httpReq, err := http.NewRequest(http.MethodPost, "http://localhost/api/v1/trimapp", bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Authorization", "Bearer "+token)

	resp, err := client.Do(httpReq)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	var parsed trimResponse
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, err
	}
	if parsed.Code != 0 {
		if parsed.Msg == "" {
			parsed.Msg = "开放接口调用失败"
		}
		return nil, fmt.Errorf("%s", parsed.Msg)
	}
	return parsed.Data, nil
}

func checkUserReadable(uid, path string) error {
	if !trimAPIAvailable() {
		return nil
	}
	uidNum, err := strconv.Atoi(uid)
	if err != nil {
		return fmt.Errorf("无效用户")
	}
	data, err := callTrimAPI("trim.file.checkUserACL", map[string]any{
		"uid":  uidNum,
		"path": path,
	})
	if err != nil {
		return fmt.Errorf("权限检查失败: %w", err)
	}
	var items []aclItem
	if err := json.Unmarshal(data, &items); err != nil {
		return fmt.Errorf("权限检查结果无效")
	}
	if len(items) == 0 || !items[0].Readable {
		return fmt.Errorf("当前用户无权读取该文件")
	}
	return nil
}

func convertDisplayPath(path string) string {
	if !trimAPIAvailable() {
		return path
	}
	data, err := callTrimAPI("trim.file.convertPath", map[string]any{
		"path":     []string{path},
		"language": "zh-CN",
	})
	if err != nil {
		return path
	}
	var parsed struct {
		Result []struct {
			SemanticPath string `json:"semanticPath"`
		} `json:"result"`
	}
	if json.Unmarshal(data, &parsed) != nil || len(parsed.Result) == 0 || parsed.Result[0].SemanticPath == "" {
		return path
	}
	return parsed.Result[0].SemanticPath
}

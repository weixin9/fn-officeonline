# Office Online 中继服务

当飞牛 NAS 无法被公网直接访问时，微软 Office Online 不能从 NAS 下载文档。本中继服务部署在公网服务器上，域名使用 `msoffice.hwxbox.cn`，由 NAS 主动连出取文件，再转发给微软预览服务。

## 工作方式

1. NAS 上的 Office Online 应用使用中继令牌向本服务注册，并保持长轮询。
2. 用户打开预览后，应用生成短时下载地址，例如：
   `https://msoffice.hwxbox.cn/d/<deviceId>/<ticket>/demo.docx`
3. 微软服务器访问该地址。
4. 中继通知对应 NAS 读取文件，并以流式方式把内容转发给微软。
5. 中继默认不把文档写入磁盘。

## 在 Debian 上运行

将对应架构的二进制复制到服务器：

```bash
sudo install -m 0755 officeonline-relay-linux-amd64 /usr/local/bin/officeonline-relay
# ARM 服务器请改用 officeonline-relay-linux-arm64
```

使用默认中继时，飞牛应用内置了下面这个令牌。自行部署时可以改成自己的令牌，并在 NAS 应用的管理员设置中填写同一个值：

```bash
sudo mkdir -p /etc/officeonline-relay
printf '%s\n' '11a462afb2281b4e9b77c3fe700876efe94066d0fc407f3a' | sudo tee /etc/officeonline-relay/relay.token
sudo chmod 600 /etc/officeonline-relay/relay.token
```

先以前台方式验证：

```bash
RELAY_TOKEN="$(sudo cat /etc/officeonline-relay/relay.token)" \
RELAY_LISTEN="127.0.0.1:8787" \
/usr/local/bin/officeonline-relay
```

健康检查：

```bash
curl -s http://127.0.0.1:8787/health
```

## systemd

`/etc/systemd/system/officeonline-relay.service`：

```ini
[Unit]
Description=Office Online Relay
After=network.target

[Service]
Type=simple
Environment=RELAY_LISTEN=127.0.0.1:8787
Environment=RELAY_TOKEN_FILE=/etc/officeonline-relay/relay.token
ExecStart=/usr/local/bin/officeonline-relay
Restart=always
RestartSec=3
NoNewPrivileges=true

[Install]
WantedBy=multi-user.target
```

```bash
sudo systemctl daemon-reload
sudo systemctl enable --now officeonline-relay
```

## Nginx 反向代理

微软 Office Online 需要稳定的 HTTPS 域名。请为 `msoffice.hwxbox.cn` 配置有效证书：

```nginx
server {
    listen 443 ssl http2;
    server_name msoffice.hwxbox.cn;

    ssl_certificate     /etc/letsencrypt/live/msoffice.hwxbox.cn/fullchain.pem;
    ssl_certificate_key /etc/letsencrypt/live/msoffice.hwxbox.cn/privkey.pem;

    client_max_body_size 200m;
    proxy_read_timeout 120s;
    proxy_send_timeout 120s;

    location / {
        proxy_pass http://127.0.0.1:8787;
        proxy_http_version 1.1;
        proxy_set_header Host $host;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;
        proxy_request_buffering off;
        proxy_buffering off;
    }
}
```

## 环境变量

| 变量 | 默认值 | 说明 |
| --- | --- | --- |
| `RELAY_TOKEN` | 无 | 中继令牌，必须与 NAS 应用管理员设置中的令牌一致 |
| `RELAY_TOKEN_FILE` | `relay.token` | 未设置 `RELAY_TOKEN` 时从该文件读取 |
| `RELAY_LISTEN` | `:8787` | 监听地址 |
| `RELAY_MAX_FILE_MB` | `200` | 单文件大小上限 |

## 隐私说明

- 中继会在预览期间接触文档内容，因为它要把文件转发给微软。
- 默认不落盘保存文档，但服务器内存、反向代理日志和微软缓存仍可能留下痕迹。
- 请只把该服务用于你有权处理的文件，并妥善保管中继令牌。
- 建议仅开放 443，中继进程本身只监听本机地址。

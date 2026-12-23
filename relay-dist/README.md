# Office Online 中继服务

当飞牛 NAS 无法被公网直接访问时，微软 Office Online 不能从 NAS 下载文档。本中继服务部署在公网服务器上，域名使用 `msoffice.hwxbox.cn`。打开文件时，NAS 先加密文档，把密文推送到中继磁盘缓存；微软下载时，中继按预览地址中的密钥解密并返回明文。

## 工作方式

1. NAS 上的 Office Online 应用使用中继令牌检测中继是否可用。
2. 用户打开预览后，应用生成短时下载凭证和随机文件密钥，加密文档后把密文推送到中继：
   `POST /v1/files`
3. 中继把密文写入磁盘缓存，默认保存 15 分钟。中继不保存文件密钥。
4. 应用把带密钥的短时下载地址交给微软，例如：
   `https://msoffice.hwxbox.cn/d/<deviceId>/<ticket>/<fileKey>/demo.docx`
5. 微软服务器访问该地址，中继用地址中的密钥解密密文，返回明文文档。
6. 凭证过期后，中继删除对应缓存文件。

NAS 应用和中继程序需要一起升级。旧版明文缓存和长轮询接口已不再提供。

## 在 Debian 上运行

将对应架构的二进制复制到服务器：

```bash
sudo install -m 0755 officeonline-relay-linux-amd64 /usr/local/bin/officeonline-relay
# ARM 服务器请改用 officeonline-relay-linux-arm64
```

使用默认中继时，飞牛应用内置了下面这个令牌。自行部署时可以改成自己的令牌，并在 NAS 应用的管理员设置中填写同一个值：

```bash
sudo mkdir -p /etc/officeonline-relay /var/lib/officeonline-relay/cache
printf '%s\n' '11a462afb2281b4e9b77c3fe700876efe94066d0fc407f3a' | sudo tee /etc/officeonline-relay/relay.token
sudo chmod 600 /etc/officeonline-relay/relay.token
sudo chmod 700 /var/lib/officeonline-relay/cache
```

先以前台方式验证：

```bash
RELAY_TOKEN="$(sudo cat /etc/officeonline-relay/relay.token)" \
RELAY_LISTEN="127.0.0.1:8787" \
RELAY_CACHE_DIR="/var/lib/officeonline-relay/cache" \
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
Environment=RELAY_CACHE_DIR=/var/lib/officeonline-relay/cache
ExecStart=/usr/local/bin/officeonline-relay
Restart=always
RestartSec=3
NoNewPrivileges=true

[Install]
WantedBy=multi-user.target
```

```bash
sudo mkdir -p /var/lib/officeonline-relay/cache
sudo chmod 700 /var/lib/officeonline-relay/cache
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

    client_max_body_size 210m;
    proxy_read_timeout 300s;
    proxy_send_timeout 300s;

    location / {
        proxy_pass http://127.0.0.1:8787;
        proxy_http_version 1.1;
        proxy_set_header Host $host;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;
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
| `RELAY_CACHE_DIR` | `cache` | 磁盘缓存目录 |
| `RELAY_CACHE_TTL_SEC` | `900` | 缓存保存秒数，默认 15 分钟 |
| `RELAY_CACHE_MAX_MB` | `2048` | 缓存总容量上限 |

## 隐私说明

- 中继磁盘缓存保存的是密文。没有预览地址中的随机密钥，无法从缓存文件还原文档。
- 微软 Office Online 必须拿到明文文档。因此微软下载时，中继会使用预览地址中的密钥解密，并在这一刻接触到明文。
- 预览地址包含短时凭证和文件密钥。有效期内，持有完整链接的一方可以下载该文件。反向代理和访问日志应避免长期保存完整下载地址。
- 缓存文件默认在预览凭证过期后删除。微软仍可能按其自身策略缓存文档。
- 请只把该服务用于你有权处理的文件，并妥善保管中继令牌。
- 建议仅开放 443，中继进程本身只监听本机地址。缓存目录不要放到网站根目录。

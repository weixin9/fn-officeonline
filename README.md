# Office Online

飞牛 fnOS 应用。使用微软 Office Online 预览 NAS 上的 Word、Excel、PowerPoint 文档。

开源仓库：[https://github.com/weixin9/fn-officeonline](https://github.com/weixin9/fn-officeonline)

应用通过统一网关访问，地址为 `/app/officeonline`。文件下载服务默认监听 IPv4 的 `18081`，不监听公网 IPv6，只提供带短时凭证的文档下载，不提供管理页面。

## 下载安装包

普通使用不必自己编译。请到 [Releases](https://github.com/weixin9/fn-officeonline/releases/latest) 下载最新构建产物：

- [officeonline.fpk](https://github.com/weixin9/fn-officeonline/releases/download/1.0.0/officeonline.fpk)：飞牛应用安装包
- [officeonline-relay-linux-amd64](https://github.com/weixin9/fn-officeonline/releases/download/1.0.0/officeonline-relay-linux-amd64)：x86_64 中继程序
- [officeonline-relay-linux-arm64](https://github.com/weixin9/fn-officeonline/releases/download/1.0.0/officeonline-relay-linux-arm64)：ARM64 中继程序

只预览文档时，下载 `officeonline.fpk` 并安装到飞牛即可。只有自行部署中继时，才需要再下载对应架构的中继程序。后续版本请以 Releases 页面上的最新文件为准。

## 功能

- 注册为 Office 文档打开方式，默认在飞牛桌面窗口内预览
- 预览页提供「打开独立 Office Online 网页」按钮
- 公网端口模式：微软直接访问 NAS 的下载端口
- 中继模式：NAS 无法被公网访问时，打开文件后先加密文档，把密文推送到 `https://msoffice.hwxbox.cn` 暂存，再由微软下载
- 按当前登录用户检查文件读取权限
- 首次使用展示隐私说明，首页可再次查看完整内容
- 按用户保存最近浏览记录
- 支持使用默认中继，也支持自行部署中继服务并填写自己的令牌

## 隐私说明

微软 Office Online 必须先下载文档才能渲染。因此：

1. 文档内容会离开 NAS，并交由微软在线服务处理。
2. 微软可能缓存文档，缓存策略由微软决定。
3. 预览地址带有短时凭证，有效期内持有完整链接的一方可以下载该文件。
4. 公网模式会把下载端口暴露到你配置的公网地址。下载服务默认关闭公网 IPv6 监听；如管理员主动开启，IPv6 地址上也会提供文档下载，存在被直接访问的风险。
5. 中继模式会让文档经过 `msoffice.hwxbox.cn`。打开文件时 NAS 会生成随机密钥并加密文档，中继磁盘只保存密文，预览凭证过期后删除。预览地址会携带该密钥；微软下载时中继解密并返回明文，因此中继在取文件时仍能接触到文档内容。
6. 请勿预览不愿交给第三方处理的敏感文件。
7. 本应用只预览，不修改源文件。

## 环境准备

构建机需要：

- Go 1.22 或更高版本
- Python 3
- 飞牛官方打包工具 [fnpack](https://developer.fnnas.com/docs/cli/fnpack/) 1.3.0 或更高版本

按开发机系统下载 fnpack：

- Windows x86：`fnpack-1.3.4-windows-amd64`
- Linux x86：`fnpack-1.3.4-linux-amd64`
- Linux ARM：`fnpack-1.3.4-linux-arm`
- macOS Intel：`fnpack-1.3.4-darwin-amd64`
- macOS Apple Silicon：`fnpack-1.3.4-darwin-arm64`

下载地址见 [fnpack 文档](https://developer.fnnas.com/docs/cli/fnpack/)。Windows 下请将文件放到仓库的 `tools\fnpack.exe`。Linux / macOS 可放到 `PATH`，或在打包时自行调用。

仓库不包含编译产物。日常安装请直接使用 [Releases](https://github.com/weixin9/fn-officeonline/releases/latest) 中的文件；只有需要自行修改源码时，才按下面步骤本地构建。

## 构建与打包

### Windows

在仓库根目录执行：

```powershell
powershell -ExecutionPolicy Bypass -File .\scripts\build.ps1
```

脚本会交叉编译 Linux amd64 / arm64 程序，生成飞牛安装包，并整理中继发布文件。

### Linux / macOS

先生成应用生命周期脚本，并交叉编译：

```bash
python3 scripts/write_cmd.py

mkdir -p fpk/app/bin dist relay-dist
cp assets/ICON.PNG fpk/ICON.PNG
cp assets/ICON_256.PNG fpk/ICON_256.PNG
cp assets/icon_64.png fpk/app/ui/images/icon_64.png
cp assets/ICON_256.PNG fpk/app/ui/images/icon_256.png

export CGO_ENABLED=0 GOOS=linux
GOARCH=amd64 go build -trimpath -ldflags "-s -w" -o fpk/app/bin/officeonline-linux-amd64 ./cmd/officeonline
GOARCH=amd64 go build -trimpath -ldflags "-s -w" -o relay-dist/officeonline-relay-linux-amd64 ./cmd/relay
GOARCH=arm64 go build -trimpath -ldflags "-s -w" -o fpk/app/bin/officeonline-linux-arm64 ./cmd/officeonline
GOARCH=arm64 go build -trimpath -ldflags "-s -w" -o relay-dist/officeonline-relay-linux-arm64 ./cmd/relay

cp relay/README.md relay-dist/README.md
cd fpk
fnpack build --nosign --directory .
cp officeonline.fpk ../dist/officeonline.fpk
```

`fnpack` 1.3.x 默认要求开发者证书。本地手动安装请使用 `--nosign`。正式上架前需要改用自己的开发者证书签名。

### 构建产物

- `dist/officeonline.fpk`：飞牛应用安装包
- `dist/officeonline-<version>.fpk`：带版本号的安装包，Windows 脚本会额外生成
- `relay-dist/officeonline-relay-linux-amd64`：x86_64 中继程序
- `relay-dist/officeonline-relay-linux-arm64`：ARM64 中继程序
- `relay-dist/README.md`：中继部署说明

当前版本号写在 `fpk/manifest` 的 `version` 字段。发布新版本前请先改这个值。

## 部署应用到飞牛

1. 从 [Releases](https://github.com/weixin9/fn-officeonline/releases/latest) 下载 `officeonline.fpk`。
2. 打开飞牛应用中心，选择手动安装。
3. 上传 `officeonline.fpk`。`--nosign` 调试包可能会提示未经验证，确认来源后继续安装即可。
4. 按向导选择公网端口模式或中继模式，并填写对应地址。
5. 如需读取指定目录，请在应用设置中完成目录授权。
6. 在文件管理器中右键 Office 文档，选择 Office Online。

也可以在飞牛设备上执行：

```bash
appcenter-cli install-fpk officeonline.fpk
```

安装后可在应用首页查看当前模式，管理员可修改访问方式、公网地址、中继地址和中继令牌。修改下载端口需要到应用设置向导中更改，并重启应用。

## 公网端口模式

适用于 NAS 可以被微软服务器访问的情况。

1. 在路由器或防火墙上，把公网端口映射到 NAS 的 `18081`。
2. 在安装向导或应用设置中填写微软可访问的完整地址，例如 `http://nas.example.com:18081`。
3. 下载服务默认只监听 IPv4。只有在需要通过 IPv6 让微软下载文档时，才在向导或管理员设置中开启公网 IPv6 监听，并重启应用。开启后请自行评估 IPv6 端口暴露风险。
4. 建议使用域名。微软预览服务对纯 IP 地址的兼容性较差。
5. 若使用 HTTPS，证书必须被公网信任。
6. 可在应用中点击「检测连通性」，确认本机下载端口已经监听。

该模式下，微软会直接从你填写的公网地址下载文档。

## 中继模式

适用于 NAS 无法被公网直接访问的情况。打开文件时，NAS 先用随机密钥加密文档，把密文推送到中继磁盘缓存；预览地址携带该密钥，微软下载时由中继解密返回。NAS 和中继程序需要一起升级到同一版本。

### 使用默认中继

1. 确认 NAS 能访问 `https://msoffice.hwxbox.cn`。
2. 安装或设置时选择中继模式。
3. 中继地址保持 `https://msoffice.hwxbox.cn`，令牌可保持内置值。

### 自行部署中继

1. 准备一台有公网 IP 的 Debian / Ubuntu 服务器，以及一个已备案或可解析的域名。
2. 从 [Releases](https://github.com/weixin9/fn-officeonline/releases/latest) 下载对应架构的中继程序：x86_64 用 `officeonline-relay-linux-amd64`，ARM64 用 `officeonline-relay-linux-arm64`。
3. 生成自己的令牌，并同时配置到中继服务器和 NAS 应用。
4. 用 Nginx 或其他反向代理为中继域名配置 HTTPS。
5. 在 NAS 应用管理员设置中填写自己的中继地址和令牌。

在服务器上安装并启动：

```bash
# 将下载到的文件放到当前目录后执行
chmod +x officeonline-relay-linux-amd64
sudo install -m 0755 officeonline-relay-linux-amd64 /usr/local/bin/officeonline-relay
# ARM 服务器请改用 officeonline-relay-linux-arm64

sudo mkdir -p /etc/officeonline-relay
openssl rand -hex 32 | sudo tee /etc/officeonline-relay/relay.token
sudo chmod 600 /etc/officeonline-relay/relay.token

sudo mkdir -p /var/lib/officeonline-relay/cache
RELAY_TOKEN="$(sudo cat /etc/officeonline-relay/relay.token)" \
RELAY_LISTEN="127.0.0.1:8787" \
RELAY_CACHE_DIR="/var/lib/officeonline-relay/cache" \
/usr/local/bin/officeonline-relay
```

健康检查：

```bash
curl -s http://127.0.0.1:8787/health
```

确认无误后，可按 `relay/README.md` 配置 systemd 和 Nginx。中继进程建议只监听本机地址，对外只开放 443。

如果继续使用默认中继 `msoffice.hwxbox.cn`，服务器上的 `RELAY_TOKEN` 必须与应用内置令牌一致。自行部署时，请把 NAS 应用中的中继地址和令牌都改成自己的值。

## 开发调试

```powershell
$env:OFFICEONLINE_DEV_HTTP="127.0.0.1:18080"
$env:TRIM_APPDEST="$pwd\.dev"
$env:TRIM_PKGETC="$pwd\.dev\etc"
$env:TRIM_PKGVAR="$pwd\.dev\var"
go run .\cmd\officeonline
```

开发模式下可用 `http://127.0.0.1:18080` 打开界面。真实预览仍要求微软能访问文档下载地址。

# 内网代理聚合网关 · 部署文档

> 适用于 Windows Server 2019/2022 / Windows 10/11，单二进制部署，无需安装运行时。
> 相关文档：[用户手册](USER-GUIDE.md) ｜ [运维 FAQ](OPS-FAQ.md) ｜ [配置参考](CONFIG-REFERENCE.md)

---

## 0. 获取程序

**方式一：从 GitHub Releases 下载（推荐，无需构建环境）**

前往 [Releases](https://github.com/jamcaaxian/intranet-proxy-gateway/releases) 下载最新版 `gateway.exe` 与 `config.yaml.example`。

**方式二：从源码构建**

需要 Go ≥ 1.22 与 Node ≥ 18，执行：

```powershell
powershell -ExecutionPolicy Bypass -File build.ps1
```

构建说明详见 [README.md「从源码构建」](../README.md#从源码构建)。

---

## 1. 交付物清单

| 文件          | 说明                                                             |
| ------------- | ---------------------------------------------------------------- |
| `gateway.exe` | 主程序（约 66MB，Go + 内嵌 mihomo 内核 + 内嵌 Web 前端，单文件） |
| `config.yaml` | 配置文件（首次部署时从 `config.yaml.example` 复制）              |
| `install.bat` | 一键安装脚本（管理员运行：放行防火墙 + 注册 Windows 服务）       |
| `build.ps1`   | 从源码构建脚本                                                   |

## 2. 部署步骤

### 2.1 准备目录

将 `gateway.exe` 与 `config.yaml` 放在同一目录，例如 `C:\gateway\`：

```
C:\gateway\
├── gateway.exe
├── config.yaml
└── data\          ← 首次运行自动创建（SQLite 库、内核缓存、日志、证书）
```

### 2.2 配置

复制 `config.yaml.example` 为 `config.yaml`，至少修改：

```yaml
proxy:
    controller_secret: "换成强随机字符串" # 内核控制器密钥，仅本机使用

admin:
    initial_password: "换成强密码" # 仅首次启动创建初始管理员时生效
```

> ⚠️ 初始管理员只在 `admins` 表为空时创建一次。之后请在管理后台「管理员管理」中修改密码。

### 2.3 安装为 Windows 服务（推荐）

1. 右键 `install.bat` → **以管理员身份运行**
2. 选择 `1` 安装服务：
    - 自动放行防火墙入站端口 **80**（Web）与 **7890**（代理）
    - 注册服务 `GatewayProxyService`（开机自启 + 崩溃自动重启）
    - 立即启动服务
3. 验证：`sc query GatewayProxyService` 状态应为 `RUNNING`

> 服务的工作目录是 `gateway.exe` 所在目录，`config.yaml`、`data/` 均按该目录解析。

### 2.4 前台运行（调试用）

```bat
cd C:\gateway
gateway.exe -config config.yaml
```

Ctrl+C 优雅退出。前台模式便于观察日志，生产环境请使用服务模式。

### 2.5 卸载

```bat
# 管理员运行 install.bat → 选择 2
# 或直接：
sc stop GatewayProxyService
gateway.exe -uninstall
```

## 3. 端口规划

| 端口 | 用途                         | 对外 | 说明                            |
| ---- | ---------------------------- | ---- | ------------------------------- |
| 80   | Web（员工端 + 管理端）       | ✅   | 员工浏览器访问 `http://网关IP/` |
| 7890 | 代理端口（mixed http+socks） | ✅   | 员工系统代理指向 `网关IP:7890`  |
| 9090 | mihomo 外部控制器            | ❌   | 仅本机 127.0.0.1，勿对外暴露    |

> 若 80 被占用，可在 `config.yaml` 修改 `server.web_port`，防火墙脚本需同步修改。

## 4. 防火墙

`install.bat` 已自动放行 80/7890。手动命令：

```bat
netsh advfirewall firewall add rule name="Gateway-Web-80" dir=in action=allow protocol=TCP localport=80
netsh advfirewall firewall add rule name="Gateway-Proxy-7890" dir=in action=allow protocol=TCP localport=7890
```

## 5. HTTPS（可选）

1. 生成自签证书（有效期 10 年）：
    ```bat
    gateway.exe -gencert
    ```
    生成 `data/cert.pem` + `data/key.pem`。
2. 修改 `config.yaml`：
    ```yaml
    server:
        https_enabled: true
    ```
3. 重启服务。客户端首次访问需信任该证书（或浏览器确认安全例外）。

> 内网信任域内也可将 `cert.pem` 导入客户机「受信任的根证书颁发机构」，消除告警。

## 6. 日志

- 服务模式：日志输出由 Windows 事件日志捕获，同时按 `config.yaml` 的 `log` 段保留在 `data/logs/`（默认 30 天）。
- 前台模式：直接输出到控制台。
- 管理后台「日志」页可在线查看审计日志（登录/操作/故障转移）。

## 7. 数据与备份

- `data/gateway.db` — SQLite 数据库（管理员、订阅、节点、会话、规则、审计日志、设置）
- 备份：停止服务后复制整个 `data/` 目录，或使用 SQLite 在线备份。
- 升级：直接替换 `gateway.exe` 后 `sc restart GatewayProxyService`，数据库自动迁移，配置与数据保留。

## 8. 常见部署问题速查

| 现象                                     | 处理                                                                           |
| ---------------------------------------- | ------------------------------------------------------------------------------ |
| 员工访问管理后台，登录显示「地址被拒绝」 | 确认 `server.listen` 为 `0.0.0.0` 且防火墙放行 80                              |
| 员工设置代理后无法上网                   | 确认 7890 防火墙放行；`curl -x http://网关IP:7890 https://www.google.com` 测试 |
| 服务启动失败（事件查看器）               | 检查 `config.yaml` 语法；端口是否被占；`data/` 是否可写                        |
| 员工端显示「未检测到代理」               | 网关 IP 无法从客户端探测到出口 IP 时属正常，见用户手册「连通性检测」           |

## 9. Linux / macOS 部署（可选）

> 程序为 Go 单二进制，可在 Linux / macOS 上以前台方式运行。**Windows 服务安装/卸载（`-install` / `-uninstall`）仅支持 Windows**；Linux 下自启请使用 systemd，macOS 请使用 launchd。

```bash
# 交叉编译（Linux amd64 / macOS arm64 等）
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -o gateway ./cmd/gateway
CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 go build -trimpath -o gateway ./cmd/gateway

# 前台运行
./gateway -config config.yaml
```

Linux systemd 服务示例：

```ini
# /etc/systemd/system/gateway.service
[Unit]
Description=Intranet Proxy Gateway
After=network-online.target

[Service]
Type=simple
WorkingDirectory=/opt/gateway
ExecStart=/opt/gateway/gateway -config /opt/gateway/config.yaml
Restart=on-failure
RestartSec=5

[Install]
WantedBy=multi-user.target
```

```bash
sudo cp gateway config.yaml /opt/gateway/
sudo systemctl daemon-reload
sudo systemctl enable --now gateway
```

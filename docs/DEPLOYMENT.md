# 内网代理聚合网关部署

## 下载与本机启动

从当前维护版本的发布页下载适合系统的二进制和 `SHA256SUMS.txt`。核对摘要后，将程序和 `config.yaml.example` 放在同一目录。Windows 安装脚本使用文件名 `gateway.exe`。

复制示例为 `config.yaml`。首次启动前，在程序所在目录执行以下命令，按提示设置唯一的管理员密码。

```powershell
Copy-Item config.yaml.example config.yaml
.\gateway.exe -config config.yaml -reset-admin
.\gateway.exe -config config.yaml
```

Linux 和 macOS 使用 `cp` 和相应的二进制。交互外可以通过 `EGRESS_GATEWAY_ADMIN_PASSWORD` 提供密码。恢复命令只更新配置所指定的账号，并记录本机恢复事件。

默认网页是 `http://127.0.0.1:18080/`，管理页在 `/admin`，代理是 `127.0.0.1:7890`。访问 `/readyz` 可检查代理监听和规则状态。缺少配置、无安全管理员或监听端口被占用会导致启动失败。

## 开放给员工网段

选定网关的实际监听 IP 和员工访问地址。将 `proxy.listen` 设置为指定接口，将 `proxy.client_cidrs` 设置为员工来源网段。多个网卡或通配监听时用 `proxy.public_address` 指定员工可以到达的 DNS 名称或 IP。

Web 监听非回环地址必须启用 HTTPS。使用内部 CA 签发的证书，或在 `server.cert_names` 列出客户端访问的名称后运行 `gateway -config config.yaml -gencert`。将可信证书安装到客户端信任库后再登录。证书命令需要空的目标路径，续签时可使用新的文件名并修改配置。

管理网段通过 `server.admin_cidrs` 独立授权。反向代理部署需填写该代理的来源 CIDR 并保留客户端请求的 Host，并配置代理覆盖 `X-Forwarded-For` 和 `X-Forwarded-Proto`，再由 TLS 提供管理入口。Web 与代理两侧看到的源 IP 决定员工粘性会话。部署在共享 NAT 后的客户端会共享分配。

混合代理的目的地址限制优先于管理员规则。需要让员工访问指定内部服务时，为其设置窄范围的 `proxy.direct_cidrs`。监控端的 mihomo HTTP 控制器由进程内接口取代。

## Windows 服务

先完成配置、管理员初始化和前台验证。以管理员身份执行 `install.bat`，安装器使用配置的绝对路径，授予服务账户对数据和证书的所需访问权限，并按配置的端口与来源创建防火墙规则。服务以 LocalService 运行，安装结束时脚本检查 SCM 的运行状态。

```powershell
.\install.bat
.\install.bat uninstall
```

使用自定义配置路径时，通过 `gateway.exe -config "C:\gateway\custom.yaml" -install` 注册。升级正在运行的服务时，安排维护时段重启以加载新版。

## Linux 和 macOS 服务

以专用低权限用户运行，用服务管理器指定程序和配置的绝对路径。Linux 配置示例根据实际安装路径调整。

```ini
[Service]
User=egress-gateway
ExecStart=/opt/egress-gateway/gateway -config /etc/egress-gateway/config.yaml
Restart=on-failure
TimeoutStopSec=30
```

进程需要读取配置、证书、密钥，并能写入 `data_dir`。使用高位端口可避免授予进程额外的绑定能力。按员工和管理网段配置防火墙。

## 升级和回退

停服务后备份配置、SQLite 数据和证书。若在线备份 SQLite，使用 SQLite 备份接口以包含 WAL 中的数据。新版本会迁移旧数据库，建议保留升级前的备份用于回退。

升级现有配置时，明确设置新增的监听地址、员工来源和管理网段。旧的控制器配置可以从 YAML 删除。曾使用内置口令的账号会在安全账号建好后停用。首次升级若只剩旧默认账号，先在本机运行 `-reset-admin`。订阅与节点凭据存储在 SQLite 中，请限制数据目录和备份访问。

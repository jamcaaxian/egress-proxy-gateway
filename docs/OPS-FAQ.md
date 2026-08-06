# 内网代理聚合网关 · 运维 FAQ

## 目录

- [内网代理聚合网关 · 运维 FAQ](#内网代理聚合网关--运维-faq)
  - [目录](#目录)
  - [1. 节点全挂 / 订阅失效](#1-节点全挂--订阅失效)
  - [2. 端口占用](#2-端口占用)
  - [3. SmartScreen 与杀毒软件](#3-smartscreen-与杀毒软件)
  - [4. netsh winhttp 与 .reg 的差异](#4-netsh-winhttp-与-reg-的差异)
  - [5. Windows 服务问题](#5-windows-服务问题)
  - [6. 性能与稳定性](#6-性能与稳定性)
  - [7. 故障演练方法](#7-故障演练方法)
    - [演练 A：节点故障转移（对应 S4/S8）](#演练-a节点故障转移对应-s4s8)
    - [演练 B：订阅失效（对应 C-5）](#演练-b订阅失效对应-c-5)
    - [演练 C：整体断网兜底](#演练-c整体断网兜底)
  - [8. 数据备份与恢复](#8-数据备份与恢复)
    - [备份内容](#备份内容)
    - [备份方式](#备份方式)
    - [恢复](#恢复)
    - [建议](#建议)

---

## 1. 节点全挂 / 订阅失效

**现象**：节点列表全部离线，员工无法访问外网。

**排查顺序**：

1. **看日志**：管理后台「日志」查看健康检查与订阅更新记录。
2. **订阅是否失效**：管理后台「订阅管理」→ 手动更新，观察是否拉到节点。
    - 订阅链接可能过期/被限流，需重新获取。
    - 部分机场订阅按 **User-Agent** 区分返回内容，且对异常 UA 返回 Cloudflare 拦截页。系统已内置多 UA 兜底（clash-verge / mihomo / v2rayN），无需手动处理。
    - 订阅格式支持：**base64(v2ray URI 列表)**、**Clash YAML**、**纯 URI 列表**（vless/vmess/ss/trojan/hysteria2/socks5/http）。
3. **健康检查目标**：`config.yaml` 中 `health.health_url`（默认 `http://www.gstatic.com/generate_204`）。
    - 该目标必须能被**所有节点**访问；若该域名在部分节点不可达，节点会被误判离线 → 更换为通用可达目标。
    - 健康检查以**连通性（状态码）**为准，不要求探测目标返回出口 IP；出口 IP 另由 `probe_targets` 尽力探测，失败不影响节点状态。
4. **探测出口 IP**：`health.probe_targets` 中目标可能被某些节点阻断 → 增加候选目标（默认已配 3 个轮换）。
5. **内核兜底**：即使节点被剔除，规则链末端 `GLOBAL`（url-test 组）仍会自动选择健康节点转发，一般不会完全断网。

**节点被误判全部 down 的历史根因**：早期版本健康检查要求探测目标响应中必须解析出出口 IP，而 `generate_204` 返回空响应体导致所有节点误判离线。已在代码中修复（连通性判定与出口 IP 解析解耦）。

**根因定位技巧**：

```bat
:: 直接经某节点拨号测试（需了解内核 controller）
curl -x http://127.0.0.1:7890 https://www.gstatic.com/generate_204 -I
```

---

## 2. 端口占用

**现象**：启动失败 / 服务起不来，事件日志提示端口被占用。

**定位**：

```bat
netstat -ano | findstr :7890
netstat -ano | findstr :80
tasklist | findstr <PID>
```

**处理**：

- 若 80 被 IIS/其它 Web 服务占用：改 `config.yaml` 的 `server.web_port`（如 8080），并同步防火墙规则。
- 若 7890 被其它代理软件占用：改 `proxy.port`，并通知员工更新代理端口。
- 端口释放后：`sc restart GatewayProxyService`。

---

## 3. SmartScreen 与杀毒软件

**现象**：员工下载代理脚本/客户端时被 SmartScreen 拦截，或杀软误报 `gateway.exe`。

**说明**：

- `gateway.exe` 为 Go 单文件二进制，**未做代码签名**，SmartScreen 会提示「未知发布者」。这是正常现象，不影响功能。
- 使用 `.bat` / `.command` 脚本设置代理（而非下载 exe）可最大程度避开 SmartScreen。

**处理**：

1. **推荐**：让员工直接按「使用教程」手动配置系统代理，不需要任何下载。
2. 或企业内网部署脚本服务器，将脚本放在公司内部 HTTPS 站点分发。
3. 如需彻底消除告警：为 `gateway.exe` 购买代码签名证书（OV/EV）并签名；或在内网域策略中放行。

**杀软误报处理**：

- 在杀软中加白名单目录 `C:\gateway\`。
- 加白 `GatewayProxyService` 服务。
- 若确属误报可提交样本给杀软厂商解除。

---

## 4. netsh winhttp 与 .reg 的差异

| 方式                                     | 作用范围                                                              | 说明                                                                          |
| ---------------------------------------- | --------------------------------------------------------------------- | ----------------------------------------------------------------------------- |
| `netsh winhttp set proxy`                | **仅本机管理员级程序**（如 Windows Update、部分系统服务、命令行工具） | 不修改 IE/浏览器代理；多数普通程序不使用                                      |
| `netsh winhttp import proxy source=ie`   | 把 IE 设置导入 winhttp                                                | 用于让系统组件跟随浏览器代理                                                  |
| `.reg` 写入 `HKCU\...\Internet Settings` | **当前用户的 IE/Edge/Chrome 等浏览器**                                | 写入 `ProxyEnable=1`、`ProxyServer=网关IP:7890`、`ProxyOverride` 本地地址旁路 |
| `.bat` 设置                              | 立即生效                                                              | 通过 `reg add` 写入注册表并刷新                                               |

**常见误区**：

- ❌ 以为 `netsh winhttp set proxy` 能影响浏览器 —— **不能**，浏览器读注册表。
- ❌ 以为改注册表能影响系统服务 —— 系统组件走 winhttp，需 `netsh winhttp set proxy` 或导入。
- ✅ 网关分发的 `.reg`/`.bat` 针对**浏览器场景**（员工日常上网），这是正确路径。
- 若需**全局透明**（含系统服务走代理），在网关上部署 TUN 模式（不在本期范围，见 PRD 未来展望）。

---

## 5. Windows 服务问题

**Q：服务安装失败？**

- 必须以**管理员**身份运行 `install.bat` 或 `gateway.exe -install`。
- 检查 `gateway.exe` 与 `config.yaml` 是否同目录；服务以 exe 所在目录为工作目录。

**Q：服务启动失败，如何看日志？**

- 事件查看器 → Windows 日志 → 应用程序 → 来源 `GatewayProxyService`。
- 或前台跑一次 `gateway.exe -config config.yaml` 观察输出。

**Q：崩溃会自动重启吗？**

- 会。安装时已配置 SCM 恢复策略（首次失败立即重启，之后 30 秒后重启，最多 3 次）。

**Q：如何升级？**

1. 备份 `data\`。
2. 替换 `gateway.exe`。
3. `sc restart GatewayProxyService`。
4. 数据库自动迁移，配置与数据保留。

---

## 6. 性能与稳定性

**Q：250 并发下的表现？**

- 设计目标：250 并发（50 源 IP × 5 连接）24h 稳定运行。
- 压测脚本见 `scripts/`（`stress-test.ps1`），可缩短时长快速验证。

**Q：端到端延迟要求？**

- 设计目标：经网关相比直连外网 RTT 增量 < 20ms（内网损耗）。
- 用 `ping` 网关 + 对比 curl 直连/经代理的 `-w "%{time_total}"`。

**Q：SQLite 并发安全？**

- 已启用 WAL + `busy_timeout` + 单写者队列，多协程并发读写安全（详见架构文档）。

**Q：如何监控？**

- 管理后台仪表盘/连接页实时查看。
- 审计日志记录关键事件。
- 系统日志保留在 `data/logs/`（默认 30 天）。

---

## 7. 故障演练方法

### 演练 A：节点故障转移（对应 S4/S8）

```bat
:: 1. 在管理后台「节点管理」将某在线节点设为"维护中"
:: 2. 观察：分配器将该节点员工迁移到其它健康节点
:: 3. 验证：被迁移员工的现有连接不断开（热重载）
:: 4. 大文件下载中途演练：下载进行中执行步骤1，确认下载不中断（S8）
:: 5. 恢复：取消维护模式，节点回归分配池
```

### 演练 B：订阅失效（对应 C-5）

```bat
:: 1. 在「订阅管理」修改订阅 URL 为无效地址
:: 2. 观察自动更新失败日志（不崩溃、不影响现有节点）
:: 3. 恢复正确 URL，手动更新成功
```

### 演练 C：整体断网兜底

```bat
:: 1. 将全部节点设为维护模式
:: 2. 员工端显示节点不可用，但内核 GLOBAL 兜底组仍尽力转发
:: 3. 恢复任一节点，系统自动恢复
```

---

## 8. 数据备份与恢复

### 备份内容

| 数据       | 位置                             | 说明                                             |
| ---------- | -------------------------------- | ------------------------------------------------ |
| 核心数据库 | `data/gateway.db`                | 管理员 / 订阅 / 节点 / 会话 / 规则 / 审计 / 设置 |
| 自签证书   | `data/cert.pem` / `data/key.pem` | 启用 HTTPS 时需一并备份                          |
| 内核缓存   | `data/` 其余文件                 | 可重新生成，非必须                               |
| 配置文件   | `config.yaml`                    | 含控制器密钥，注意保密                           |

### 备份方式

**方式一：停止服务后整体复制（最稳妥）**

```bat
sc stop GatewayProxyService
xcopy C:\gateway\data C:\backup\gateway-data\ /E /I
sc start GatewayProxyService
```

**方式二：SQLite 在线备份（不停服）**

使用任意 SQLite 客户端（如 DB Browser for SQLite）执行：

```sql
VACUUM INTO 'C:/backup/gateway.db';
```

> 数据库已启用 WAL 模式，在线备份请使用 `VACUUM INTO` 或 `sqlite3 .backup`，不要直接复制主库文件。

### 恢复

```bat
:: 1. 停止服务
sc stop GatewayProxyService
:: 2. 用备份替换 data\gateway.db（保留当前 config.yaml）
:: 3. 启动服务
sc start GatewayProxyService
```

### 建议

- 定时备份任务（如每日）放入 `data\` 所在磁盘之外，避免同盘故障。
- 升级前**必须**先备份（见 §5 升级流程）。
- `config.yaml` 含 `controller_secret` 等密钥，备份时应加密存放。

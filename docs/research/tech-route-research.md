# 内网代理聚合网关 · 技术路线调研报告

> 调研日期：2026-08-06 ｜ 角色：技术调研（只研究，不写产品代码）
> 方法：全部结论基于**一手来源**（metacubex/mihomo 源码、MetaCubeX/Meta-Docs 官方文档、sing-box 官方文档、gost 官方文档、GitHub 官方仓库/Issue/PR），社区讨论作为佐证并标注。
> 注：本环境中无法直接抓取 Reddit 页面，因此社区佐证改用 mihomo 官方仓库的 Issues / Discussions（与 Reddit 同级的真实用户讨论），并逐一标注来源。

---

## A. mihomo 内嵌为 Go 库的可行性

### A1. 库化入口（结论：✅ 可行，官方明确支持以库形式嵌入）

- mihomo 的**官方启动序列就是「库调用」**：`main.go` 只做 flag 解析 + 调用 `hub.Parse(configBytes, options...)`，随后 `hub.Parse` 内部完成解析 + `hub.ApplyConfig` 启动全部监听（HTTP/SOCKS/mixed 代理、DNS、TUN、external-controller）。第三方程序照抄这一条路径即可：
    - `hub.Parse(configBytes, options...)` —— 启动入口，`options` 为函数式选项：`hub.WithExternalController`、`hub.WithSecret`、`hub.WithExternalUI` 等；
    - `executor.ParseWithBytes(buf)` / `executor.ParseWithPath(path)` —— 只解析并校验 Clash YAML，不启动（`-t` 测试模式用的就是它）；
    - `executor.ApplyConfig(cfg, force)` —— 热重载入口，注释明确写着 "dispatch configure to all parts **without** ExternalController"（进程内直接驱动，不需要走 HTTP API）；
    - `executor.Shutdown()` —— 优雅退出。
- **官方项目自身就把 mihomo 当库用**：MetaCubeX 官方仓库 `meta-rules-converter` 的 go.mod 直接 `require github.com/metacubex/mihomo v1.19.17` 并 `import` 其 `config`/`rules/provider`/`constant/provider` 包。
- 社区同样做法的代表（均为把 mihomo 当 Go 库/内核嵌入的独立程序）：
    - `mihomo-party-org/clash-party`（25.8k★，桌面 GUI，内核为 mihomo core）；
    - `JimZhang168872/vpnkit`（Go TUI/CLI，管理 mihomo 内核的订阅、规则路由）；
    - `gentslava/submerge`（TypeScript，拉取订阅→拼 mihomo 配置→经 REST API 控制内核→暴露本地 SOCKS/HTTP 代理）；
    - `conversun/fnos-mihomo-dashboard`（Go，订阅管理 + 状态 + 反代 MetaCubeXD）。

来源：

- https://github.com/MetaCubeX/mihomo/blob/Meta/hub/hub.go
- https://github.com/MetaCubeX/mihomo/blob/Meta/hub/executor/executor.go
- https://github.com/MetaCubeX/mihomo/blob/Meta/main.go
- https://github.com/MetaCubeX/meta-rules-converter/blob/main/go.mod
- https://github.com/mihomo-party-org/clash-party
- https://github.com/JimZhang168872/vpnkit
- https://github.com/gentslava/submerge

### A2. 已知的坑（结论：⚠️ 有坑，均可规避）

1. **GPL-3.0**：mihomo `LICENSE` 为 GPL-3.0（已核对全文）。内嵌后你的二进制整体被传染为 GPL-3.0，对外分发需开源并提供源码。**内部使用/自研闭源部署是允许的，商用对外分发必须合规处理**（这正是要和管理层确认的点）。
2. **embedMode 限制（重要！）**：`hub/route/server.go` 里有 `embedMode` + `SetEmbedMode(embed)`。一旦开启嵌入模式，external-controller 的 **`PUT/PATCH /configs` 和 `/restart` 会被禁用**（configs.go / server.go 里 `if !embedMode` 守卫）。含义：**热重载不要走 HTTP API，直接进程内调 `executor.ApplyConfig(cfg, force)`**。监控类 API（/connections、/traffic、/logs、/proxies、/group、/rules、/providers）在 embedMode 下**不受影响**。
3. **GEO 数据文件**：GEOIP/GEOSITE 规则需要 `geoip.metadb`/`geoip.dat`/`geosite.dat` 等文件（`updater` 包可自动下载，也可启动时校验）。若只用手写 SRC-IP-CIDR / DOMAIN 规则可完全避开。
4. **依赖体积/二进制尺寸**：mihomo 拉入 sing 系、quic-go、tun 等大量依赖，二进制 ~50–100MB 量级；Windows 官方 release 本身即提供（`mihomo-windows-amd64-*.zip`），CGO-free 构建在 Windows/amd64 已验证可行（官方 PR #3028 的 CI 里明确列出 `CGO-free with_gvisor builds passed for windows/amd64`）。
5. **与 Web 框架同进程的冲突**：mihomo external-controller 用独立的 `chi` router + 独立 listener，不占全局 mux，**与 gin/net/http 无路由冲突**；但其 `log` 包是进程级单例（可用 `log.Subscribe()` 接管日志到自己的系统），且 `main.go` 里有对 `net.DefaultResolver` 的防御性改写（**库化时不要照抄 main.go 这一段**）。
6. **版本更迭风险**：社区有同一配置跨版本出现回归的先例（issue #2563：王者荣耀 1.19.19/20 版 UDP ping 恶化、1.19.18 正常）。生产建议**锁定并回归测试固定版本**。

来源：

- https://github.com/MetaCubeX/mihomo/blob/Meta/LICENSE
- https://github.com/MetaCubeX/mihomo/blob/Meta/hub/route/server.go
- https://github.com/MetaCubeX/mihomo/blob/Meta/hub/route/configs.go
- https://github.com/MetaCubeX/mihomo/issues/2563
- https://github.com/MetaCubeX/mihomo/pull/3028

---

## B. external-controller REST API

### B1. PUT /configs（force=true/false）热重载对存量连接的影响（结论：✅ 新连接用新配置，存量连接不断）

源码证据（`hub/executor/executor.go` 的 `ApplyConfig` → `updateListeners`）：

- `updateListeners(general, listeners, force)`：**force=false 时直接 return，不重建任何监听器**（只同步自定义 inbound）；**force=true 才重建**主监听器（`listener.ReCreateHTTP/Socks/Mixed/...`）。
- 即便 force=true，`ReCreate*` 内部也会先比较 `RawAddress() == addr`：**地址/端口没变就直接 return，根本不 close 原 socket**（listener/listener.go）。
- 规则与代理（`updateRules`/`updateProxies`）无论 force 与否都全量替换；存量 TCP 连接由 `tunnel/statistic` 的 manager 独立持有，重载不触碰它们——**旧连接继续走旧节点，新连接按新规则匹配**（tunnel/tunnel.go 的 `match()` 每次按 RLock 读当前 rules/proxies）。
- 真实用户佐证：issue #1016 中用户实测"订阅刷新后并不会导致所有连接都断开"。

**操作建议**：纯规则/节点变更用 `force=false`；端口/allow-lan 等监听参数变更用 `force=true`（端口没变时同样不重建 socket）。两者都不掉存量连接。

来源：

- https://github.com/MetaCubeX/mihomo/blob/Meta/hub/executor/executor.go
- https://github.com/MetaCubeX/mihomo/blob/Meta/listener/listener.go
- https://github.com/MetaCubeX/mihomo/blob/Meta/tunnel/tunnel.go
- https://github.com/MetaCubeX/mihomo/issues/1016

### B2. 动态增删规则（结论：⚠️ 无「加一条规则」的原子 API，需全量重载；但有按索引禁用规则的轻量接口）

- `PATCH /configs` 支持的字段（configs.go `configSchema`）只有：各端口（port/socks-port/redir-port/tproxy-port/mixed-port）、tun、tuic-server、ss/vmess 入站配置、allow-lan、skip-auth-prefixes、lan-allowed/disallowed-ips、bind-address、mode、log-level、ipv6、sniffing、tcp-concurrent、find-process-mode、interface-name。**不含 rules/proxies**。
- 官方文档另有 `PATCH /rules/disable`：按规则索引临时禁用/启用（`{"0": false, "1": true}`），**重启后失效**——适合"临时封某用户"这类操作。
- 增加/修改一条 SRC-IP-CIDR 每用户规则 = 重新生成配置并 `PUT /configs`（或进程内 `executor.ApplyConfig`）全量重载。重载本身毫秒级、不断连（见 B1），几十人规模完全够用。
- 另有 `/restart`（POST，整核重启，会断连）与 `/providers/proxies/:name`（PUT，仅刷新某订阅，不断连）。

来源：

- https://github.com/MetaCubeX/Meta-Docs/blob/main/docs/api/index.md（运行配置/规则/规则集合章节）
- https://github.com/MetaCubeX/mihomo/blob/Meta/hub/route/configs.go

### B3. GET /connections 结构与实时监控（结论：✅ 完全支撑实时监控与按源 IP 聚合，且原生支持 WebSocket）

- 返回结构（`statistic.DefaultManager.Snapshot()`，官方文档逐字段列出）：`downloadTotal`/`uploadTotal`/`memory` + `connections[]`，每条含：
    - `id`、`metadata`（network/type/**sourceIP**/**sourcePort**/destinationIP/destinationPort/host/进程名等）、
    - `upload`/`download`（该连接已传字节）、`start`（建立时间）、
    - `chains`/`providerChains`、`rule`（命中规则类型）、`rulePayload`（命中规则内容）。
- **实时订阅**：`GET /connections` 带 `Upgrade: websocket` 头 + `?interval=毫秒`（默认 1000ms）即建立 WS 持续推送快照（connections.go）；`/traffic`（up/down/upTotal/downTotal，每秒）、`/logs`、`/memory` 同样支持 WS 与 HTTP 流式（server.go）。
- **按源 IP 聚合**：直接以 `metadata.sourceIP` 为键统计连接数与字节数即可，无需自定义埋点。
- WS 鉴权：浏览器 WS 无法带 Authorization 头，官方支持 `?token=` 查询参数（server.go `authentication`）。
- 补充：external-controller 还支持 **Windows 命名管道**（`\\.\pipe\...`），可避免本地 TCP 监听暴露。

来源：

- https://github.com/MetaCubeX/mihomo/blob/Meta/hub/route/connections.go
- https://github.com/MetaCubeX/mihomo/blob/Meta/hub/route/server.go
- https://github.com/MetaCubeX/Meta-Docs/blob/main/docs/api/index.md（连接/流量章节）

### B4. /proxies 与延迟测试用于健康检查（结论：✅ 可用，且 provider 级接口更适合逐节点测）

- `GET /proxies/:name/delay?url=&timeout=&expected=` → `{"delay": 毫秒}`（proxies.go 调 `proxy.URLTest`）；`/group/:name/delay` 返回组内全部节点延迟 map。
- 更贴合本项目的：**`GET /providers/proxies/:provider/proxies/:node/healthcheck?url=&timeout=`**——对订阅里单个节点测延迟，无需整组测试。
- 注意：`/proxies/:name/delay` 只能测「当前存在的代理名」，且 mihomo 不提供"出口 IP"查询——**出口 IP 需控制面自己经节点建连后请求 ipify 等接口探测**（与 PRD 已有设计一致）。

来源：

- https://github.com/MetaCubeX/mihomo/blob/Meta/hub/route/proxies.go
- https://github.com/MetaCubeX/Meta-Docs/blob/main/docs/api/index.md（代理/代理集合章节）

---

## C. 按源 IP 每用户路由

### C1. mihomo SRC-IP-CIDR（结论：✅ 支持，且规则目标可直接写具体节点名）

- 规则类型常量含 `SrcIPCIDR`（constant/rule.go）；解析器 `rules/parser.go` 显式 `case "SRC-IP-CIDR": RC.NewIPCIDR(payload, target, WithIPCIDRSourceIP(true), WithIPCIDRNoResolve(true))`——按**源 IP** 匹配、不触发 DNS 解析。
- 官方文档「路由规则」明确列出 `SRC-IP-CIDR 匹配来源 IP 地址范围`，示例 `SRC-IP-CIDR,192.168.1.201/32,DIRECT`，并说明规则**自上而下顺序匹配**。
- 运行态证据：issue #1638（Windows 11 环境）日志出现 `match SrcIPCIDR(198.20.0.1/16) using DIRECT`；issue #1737（路由器）用 `SRC-IP-CIDR,192.168.0.127/32,DIRECT` 实现"指定设备直连"。
- **规则目标可否填节点名**：可以。tunnel 的 `match()` 对命中规则的 `ada` 目标做 `proxies[ada]` 查表，而 `proxies` map 同时包含**具体节点与策略组**（provider 的节点会并入该 map）。即 `SRC-IP-CIDR,10.10.1.5/32,某节点名` 直接生效；目标不存在则该规则静默跳过（可作为兜底容错）。
- 额外能力（备选）：`IN-USER`/`IN-NAME` 可结合入站认证做用户维度路由；`SUB-RULE`/`AND`/`OR`/`NOT` 可组合；`SRC-IP-SUFFIX`、`SRC-GEOIP`、`SRC-IP-ASN` 可用作补充；新 PR #2894 还支持 fake-ip-filter 中使用 SRC-IP-CIDR。

来源：

- https://github.com/MetaCubeX/mihomo/blob/Meta/constant/rule.go
- https://github.com/MetaCubeX/mihomo/blob/Meta/rules/parser.go
- https://github.com/MetaCubeX/mihomo/blob/Meta/tunnel/tunnel.go
- https://github.com/MetaCubeX/Meta-Docs/blob/main/docs/config/rules/index.md
- https://github.com/MetaCubeX/mihomo/issues/1638、/1737、/pull/2894

### C2. 对照：sing-box source_ip_cidr（结论：✅ 能力对等，语义略有不同）

官方文档（sing-box.sagernet.org/configuration/route/rule/）：`source_ip_cidr` 匹配源 IP CIDR，另有 `source_ip_is_private`（1.8+）、`source_mac_address`/`source_hostname`（1.14+，仅 Linux/macOS）、入站 `auth_user` 匹配、`rule_set`（含 `rule_set_ip_cidr_match_source` 让规则集内 IP-CIDR 匹配源 IP）、逻辑规则与规则动作。sing-box 的规则**默认是 AND 组合**（同一条规则内各字段取交集），且以 JSON 配置，与 Clash 的"每行一条、顺序匹配"模型不同——迁移时需注意映射。

来源：https://sing-box.sagernet.org/configuration/route/rule/

### C3. 社区讨论（结论：⚠️ "按客户端 IP 每用户分配不同节点"没有现成成品，属空白/自研点）

GitHub 侧证据（官方仓库 Issues/Discussions，标注为社区来源）：

- #1737、#1638 证实"按设备/源 IP 分流"是常见玩法且工作正常；
- PR #2894 与 discussion #2545 展示 SRC-IP-CIDR 在 fake-ip DNS 侧的扩展需求；
- **没有任何主流开源项目做"网关按源 IP 给每个员工分配不同出口节点 + 手动切换 + 热重载"**——现有项目（见 E1）全是"一个节点一个端口"的节点池或单用户管理，与我们的形态不同。这既是空白也说明需要自研。
- 注：Reddit（r/ClashMeta、r/selfhosted 等）在本调研环境中无法直接抓取，故以 mihomo 官方仓库 Issues/Discussions 作为等价的社区一手来源。

来源：

- https://github.com/MetaCubeX/mihomo/issues/1737、/1638、/pull/2894、/discussions/2545

---

## D. 替代方案对比

### D1. sing-box 以 Go 库方式嵌入（结论：✅ 成熟可行，且有与本项目几乎同形态的先例）

- 官方库接口：`box.New(box.Options{Context, ...})`（`github.com/sagernet/sing-box/box`）；官方 `experimental/libbox` 封装了平台级库化（SagerNet/Karing 等移动端即用它）。
- **强先例**：`daimon3332/easy-proxies`（Go，~190★）——"sing-box-powered proxy subscription importer, concurrent node tester, lifecycle manager, and **multi-port/pool gateway**. Supports Clash/Mihomo YAML, Base64 and proxy URIs, with WebUI and REST API"，其 go.mod 直接 `require github.com/sagernet/sing-box v1.12.12` + `modernc.org/sqlite v1.37.1`。**这就是"Go 控制面 + 内嵌内核 + 订阅解析 + SQLite"的现成参考实现**。
- sing-box 官方还提供 experimental clash-api（Clash 兼容控制器，experimental 状态）与规则动作模型。
- 注意：sing-box 许可证与 mihomo 同为 GPL 系，本次未逐字核对，需在使用前确认。

来源：

- https://github.com/SagerNet/sing-box/tree/dev/experimental/libbox
- https://github.com/daimon3332/easy-proxies（含 go.mod）
- https://sing-box.sagernet.org/configuration/experimental/clash-api/

### D2. gost v3（结论：⚠️ 可链式转发，但不解析 Clash 订阅、无按源 IP 分发、无逐连接监控）

官方文档（gost.run）功能清单确认：

- ✅ **链式转发**：`Chain`/`Hop` 多级转发链（HTTP→SS→VMess 等任意组合），`-F` 语义的 chain 上游，支持 HTTP/SOCKS5/SS/Relay 等 handler+connector。
- ✅ 负载均衡（hop/selector）、路由控制、bypass、准入控制（可按源 IP 过滤）、动态配置、Web API、Prometheus 指标。
- ❌ **不支持 Clash 订阅解析**（官方功能列表无订阅/Clash 项）；
- ⚠️ **无"按源 IP 选不同上游节点"的一等公民能力**（bypass 可按源 IP 放行/拦截，但"按源 IP 决定走哪个节点"要靠自己拼多个 service）；
- ⚠️ **无 mihomo 那种 /connections 逐连接（含源 IP、规则、流量）粒度的监控**，实时"每员工连接数/流量"只能靠 Prometheus 或自研。

来源：https://gost.run/en/

### D3. 四维度对比结论（订阅解析 / 每用户路由 / 健康检查 / Windows 单二进制）

| 维度                           | 内嵌 mihomo                                 | 内嵌 sing-box                      | gost v3       |
| ------------------------------ | ------------------------------------------- | ---------------------------------- | ------------- |
| Clash 订阅解析                 | ✅ 库内原生（provider+config）              | ✅ easy-proxies 已实证             | ❌ 无         |
| 按源 IP 每用户路由             | ✅ SRC-IP-CIDR + 目标可写节点名             | ✅ source_ip_cidr（JSON/AND 语义） | ⚠️ 非一等公民 |
| 健康检查（逐节点延迟）         | ✅ /providers/.../healthcheck + 自测出口 IP | ✅ urlTest 出站 + 自测             | ⚠️ 需自研     |
| 实时连接监控（源IP/流量/规则） | ✅ /connections WS                          | ✅（Clash API 或自研）             | ⚠️ 仅指标级   |
| Windows 单二进制               | ✅ 官方出 Windows 版                        | ✅                                 | ✅            |

**结论：mihomo 与 sing-box 两条路线都可行，gost 不适合做本项目的路由内核。** mihomo 是当前 PRD 选型，且 B/C 全部能力已逐一验证为绿；sing-box 是等价的备用内核（easy-proxies 是现成蓝本）。

---

## E. 现有相似项目

### E1. 与需求最接近的开源项目（结论：⚠️ 均未覆盖"按源 IP 每用户路由"，即我们值得自研的部分）

| 项目                               | 语言/形态       | 覆盖能力                                                            | 未覆盖（我们的自研点）               |
| ---------------------------------- | --------------- | ------------------------------------------------------------------- | ------------------------------------ |
| **PoolX**（Rain-kl/PoolX，~286★）  | TS+clash/glider | 节点导入→**多端口代理池**、GUI                                      | 无每用户源 IP 路由、无员工分配       |
| **easy-proxies**（daimon3332）     | Go + sing-box   | 订阅导入(Clash/Base64)、并发测速、**多端口/节点池网关**、WebUI+REST | 无按源 IP 每用户路由（按端口分节点） |
| **submerge**（gentslava）          | TS              | 订阅聚合→拼 mihomo 配置→REST 控核→本地 SOCKS/HTTP                   | 单用户、无每用户切换/监控聚合        |
| **vpnkit**（JimZhang168872）       | Go TUI          | mihomo 内核管理、订阅、规则路由                                     | 单机单用户、非 Windows 服务          |
| **Clash Verge Rev / mihomo-party** | 桌面客户端      | mihomo 内核管理（非服务端）                                         | 无服务端多用户概念                   |
| **metacubexd / zashboard**         | 面板            | external-controller 可视化                                          | 只读控制器，非网关                   |

结论：**没有任何一个项目做"订阅→节点管理→按员工源 IP 分配节点→手动切换+热重载→实时连接监控"的组合**。本项目的差异化在"每用户路由 + 管理面"，值得自研；内核与控制面均可复用现成组件。

来源：

- https://github.com/Rain-kl/PoolX
- https://github.com/daimon3332/easy-proxies
- https://github.com/gentslava/submerge
- https://github.com/JimZhang168872/vpnkit
- https://github.com/clash-verge-rev/clash-verge-rev 、https://github.com/mihomo-party-org/clash-party
- https://github.com/MetaCubeX/metacubexd 、https://github.com/Zephyruso/zashboard

### E2. 社区常见坑（基于 mihomo 官方仓库 Issues，标注为社区来源）

- 热重载不断连被用户实测确认（#1016）；但 fake-ip 缓存/旧 IP 导致浏览器连旧地址的问题存在（#1016 的 Fastly 案例），网关侧建议 `store-fake-ip: false` 或注意 DNS 缓存策略。
- Windows 上 TUN 相关坑多（DNS 劫持死循环 #1638、IPv6 禁用不彻底 #2254、TUN 影响睡眠 #941），**但本项目只用 HTTP/SOCKS 代理入站、不启 TUN，可整体避开**。
- 以服务方式运行 Windows 的 mihomo 是成熟做法：Verge 即通过独立 Go 写的 service 组件运行（#2426 的 "Running Mode: Service"），mihomo 官方 PR #3062 也关联了 clash-verge-rev #7532 的 Windows 连接耗尽问题。
- 版本回归风险（#2563，见 A2）。

---

## F. Windows 部署

### F1. Go 程序注册 Windows 服务（结论：✅ 原生 svc 最契合单 .exe；NSSM/WinSW 为免写代码的备选）

| 方案                                    | 说明                                                                                                               | 坑                                                                                                   |
| --------------------------------------- | ------------------------------------------------------------------------------------------------------------------ | ---------------------------------------------------------------------------------------------------- |
| **原生 `golang.org/x/sys/windows/svc`** | 官方 Go 包，嵌入 SCM 生命周期，完全单 .exe；社区先例：clash-verge-rev 的 `clash-verge-service` 即 Go 原生 svc 实现 | 需自己处理 Install/Uninstall/Run 与日志重定向（可用 `log.Subscribe()` 接到文件），代码量 ~100–200 行 |
| **NSSM**（nssm.cc）                     | 经典服务封装器，把任意 exe 包成服务，GUI 配置                                                                      | 多一个外部组件，不符合"单 .exe"；配置改动走注册表                                                    |
| **WinSW**（github.com/winsw/winsw）     | XML 配置声明式包装 exe 为服务                                                                                      | 需随附 winsw.exe + xml                                                                               |

**推荐**：优先原生 `x/sys/windows/svc`（满足单二进制部署、无外部依赖）；如想快速交付也可先用 NSSM/WinSW。

来源：

- https://pkg.go.dev/golang.org/x/sys/windows/svc
- https://nssm.cc/
- https://github.com/winsw/winsw
- https://github.com/clash-verge-rev/clash-verge-rev
- https://github.com/MetaCubeX/mihomo/issues/2426（社区，Running Mode: Service）

### F2. mihomo 官方对 Windows 后台服务的推荐（结论：⚠️ 无官方 Windows 服务文档，仅有 Linux systemd）

官方 `Meta-Docs/docs/startup/service/index.md` 只有 systemd 一节（Linux）；官方 release 提供 Windows 二进制，但"以服务方式常驻"留给第三方（Verge service / NSSM）解决。我们的 Go 控制面本身就是宿主进程，把 mihomo 以库方式嵌入后，"Windows 服务"只落在**我们自己的进程**上（用 F1 的原生 svc），这比"单独跑 mihomo 进程再包服务"更干净。

来源：

- https://github.com/MetaCubeX/Meta-Docs/blob/main/docs/startup/service/index.md

---

## G. SQLite 无 CGO

### G1. modernc.org/sqlite vs mattn/go-sqlite3（结论：✅ 本项目选 modernc 无 CGO）

| 维度         | **modernc.org/sqlite**                                                       | **mattn/go-sqlite3**                                                                            |
| ------------ | ---------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------- |
| CGO          | ❌ 无 CGO（C 转译纯 Go，`CGO_ENABLED=0` 可构建）                             | ⚠️ **必须 cgo**（README：需 `CGO_ENABLED=1`+gcc，Windows 需 TDM-GCC 等工具链）                  |
| 许可证       | BSD-3（GitLab 主仓库 cznic/sqlite）                                          | MIT                                                                                             |
| WAL          | ✅ 支持（标准 PRAGMA journal_mode=WAL）                                      | ✅ 支持（DSN `_journal_mode=WAL`）                                                              |
| 并发写       | 与 sqlite 语义一致（单写者）                                                 | 与 sqlite 语义一致；README FAQ 明确"database is locked → `cache=shared` + `SetMaxOpenConns(1)`" |
| Windows      | ✅                                                                           | ✅（但依赖 cgo 工具链，跨编译麻烦）                                                             |
| 同类项目先例 | **easy-proxies（Go+sing-box 网关）go.mod 即用 `modernc.org/sqlite v1.37.1`** | —                                                                                               |

**结论：选 modernc.org/sqlite**——无 CGO 才能保证 Windows 单 .exe 无工具链依赖、CI 可跨编译。

来源：

- https://gitlab.com/cznic/sqlite（README，含性能对比入口）
- https://pkg.go.dev/modernc.org/sqlite
- https://github.com/mattn/go-sqlite3（README）
- https://github.com/daimon3332/easy-proxies/blob/main/go.mod

### G2. 连接池/并发写入的正确姿势（结论：✅ single-writer + WAL + busy_timeout）

- SQLite 同一时刻**只有一个写事务**；读可并发（WAL 下读者不阻塞写者、写者不阻塞读者）——官方 WAL 文档：https://www.sqlite.org/wal.html。
- 推荐实践：
    1. `PRAGMA journal_mode=WAL`（读写并发好）；
    2. `PRAGMA busy_timeout=5000`（等待锁而非立刻报 locked）；
    3. **单写者模式**：所有写操作串行到一个 goroutine/队列（或 `SetMaxOpenConns(1)` 兜底写库），避免 `database is locked`；
    4. 连接池调参：`SetMaxOpenConns` 适度、读多写少场景池化读连接。
- mattn README 对 "database is locked" 的官方建议即为 `cache=shared` + `SetMaxOpenConns(1)`（可作对照）；modernc 行为一致。

来源：

- https://www.sqlite.org/wal.html
- https://github.com/mattn/go-sqlite3（FAQ 章节）
- https://gitlab.com/cznic/sqlite（README）

---

## H. 订阅解析

### H1. 复用 mihomo 库内订阅解析（结论：✅ 可直接复用，无需自写）

- `adapter/provider/parser.go` 的 `ParseProxyProvider` 原生支持三种 provider：**http**（`resource.NewHTTPVehicle` 拉取 URL，支持自定义 header、size-limit）、**file**、**inline**（内联节点列表），并内置 `health-check`（enable/url/interval/timeout/lazy/expected-status）、`filter`/`exclude-filter`/`exclude-type`、`override`（节点名替换/字段覆写）。订阅内容（**base64 或 Clash YAML**）由库内解析成节点列表并并入 `tunnel` 的 proxies map。
- 两种落地方式：
    1. **省事**：生成配置时声明 `proxy-providers: { xxx: { type: http, url: ..., interval, health-check } }`，让 mihomo 自己拉取/解析/定时刷新（`PUT /providers/proxies/:name` 可随时手动刷新）；
    2. **可控**：控制面自己下载订阅 → 复用 `config.Parse` / provider parser 解析出节点清单存入 SQLite → 按分配策略生成配置再 `executor.ApplyConfig`。两者可并存。
- 官方 proxy-providers 文档：https://github.com/MetaCubeX/Meta-Docs/blob/main/docs/config/proxy-providers/index.md

来源：

- https://github.com/MetaCubeX/mihomo/blob/Meta/adapter/provider/parser.go
- https://github.com/MetaCubeX/Meta-Docs/blob/main/docs/config/proxy-providers/index.md

### H2. 独立 Clash 订阅解析库（结论：⚠️ Go 生态没有比"复用 mihomo/sing-box"更值得引入的独立库）

- **首选仍是复用内核**：mihomo 的 `config`/`provider` 包、sing-box 的订阅解析（easy-proxies 用 sing-box 直接吃 Clash/Mihomo YAML + Base64，实证可行）。
- 独立项目可作参考而非依赖：`Sub-Store`（sub-store-org/Sub-Store，JS，订阅管理/转换的事实标准）、`subconverter`（tindy2013/subconverter）等。没有公认的"轻量 Go 专用 clash 订阅解析库"；自研解析会重复踩坑（SSR 混淆、vmess/vless 多传输、hysteria2 等协议细节），不建议。

来源：

- https://github.com/sub-store-org/Sub-Store
- https://github.com/daimon3332/easy-proxies

---

## 【对当前技术路线的总体评估】

逐点核对「Go 控制面 + 内嵌 mihomo + SRC-IP-CIDR 每用户规则 + PUT /configs 热重载 + external-controller 实时监控 + modernc SQLite + Windows 服务」：

| 技术点                     | 结论              | 说明                                                                                                                                 |
| -------------------------- | ----------------- | ------------------------------------------------------------------------------------------------------------------------------------ |
| Go 控制面 + 内嵌 mihomo 库 | ✅ 可行           | `hub.Parse`/`executor.ApplyConfig`/`executor.ParseWithBytes` 即官方库化入口；官方 meta-rules-converter 与多个社区项目实证            |
| SRC-IP-CIDR 每用户规则     | ✅ 可行           | 规则类型存在且运行时验证；**规则目标可直接写具体节点名**（不必是组）                                                                 |
| 热重载                     | ⚠️ 需调整实现方式 | **不要走 HTTP `PUT /configs`（embedMode 下会被禁用），改为进程内 `executor.ApplyConfig(cfg, force)`**；无论 force 与否存量连接都不掉 |
| 实时连接监控               | ✅ 可行           | `/connections` 原生 WebSocket 订阅，含 sourceIP/upload/download/start/rule，可按源 IP 聚合；另有 `/traffic`、`/logs` WS              |
| 健康检查                   | ✅ 可行（补一块） | 逐节点延迟用 `/providers/proxies/:n/proxies/:name/healthcheck`；**出口 IP 需控制面自己经节点探测**（mihomo 不提供）                  |
| modernc SQLite             | ✅ 可行           | 无 CGO、WAL、单写者模式；同类网关 easy-proxies 即此组合                                                                              |
| Windows 服务               | ✅ 可行           | 原生 `x/sys/windows/svc`（单 .exe）；NSSM/WinSW 为备选；mihomo 官方无 Windows 服务文档，但嵌入后此职责只在我们的进程                 |

**风险与需调整点**：

1. **许可合规（最高优先级）**：mihomo 为 GPL-3.0，内嵌后整包受其约束；内部部署无碍，对外分发须开源或更换内核——需与决策层确认。
2. **热重载路径**：PRD 写的是「PUT /configs」，调研证明嵌入模式下应改为进程内 `executor.ApplyConfig`（API 能力不受影响，甚至更高效）；若坚持走 HTTP，则不能开 embedMode。
3. **GEO 资产**：若规则大量用 GEOIP/GEOSITE，需处理 geoip/geosite 数据文件（下载/自动更新）；纯 SRC-IP-CIDR+DOMAIN 规则可规避。
4. **版本锁定**：mihomo 偶发跨版本回归（#2563），需固定版本 + 回归测试。
5. **是否有必要切换内核（sing-box/gost）**：
    - **gost：不建议**（无订阅解析、无逐连接监控、无按源 IP 一等能力）；
    - **sing-box：可作 B 计划**——官方 `box`/libbox 支持库化，且 easy-proxies 已实证"Go + sing-box + modernc SQLite"的订阅导入+节点池网关形态；`source_ip_cidr` 能力对等。**当前无需切换**：mihomo 路线所有关键点已验证为绿，切换只应在"许可合规不可解"或"mihomo 维护风险不可控"时触发，届时 easy-proxies 是现成蓝本。
6. **明确的自研边界**：按源 IP 每用户分配 + 管理面（员工/节点/分配/切换/热重载编排）+ 出口 IP 探测 + Windows 服务集成——现有开源项目（PoolX/easy-proxies/submerge/vpnkit 等）均未覆盖，这是本项目值得做的部分。

**一句话结论**：当前技术路线**成立**；唯一必须的调整是把「PUT /configs 热重载」改为「进程内 executor.ApplyConfig」，并提前落实 GPL-3.0 合规决策；sing-box 作为等价备用内核保留（有现成先例），gost 排除。

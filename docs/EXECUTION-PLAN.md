# 内网代理聚合网关 · 详细执行计划（EXECUTION PLAN）

> 本文保留原始需求与规划。实际构建、部署和运行行为见 [当前部署文档](DEPLOYMENT.md)。


| 项目       | 内容                                                                               |
| ---------- | ---------------------------------------------------------------------------------- |
| 版本       | v1.0                                                                               |
| 日期       | 2026-08-06                                                                         |
| 上游依据   | `docs/PRD.md`（v1.0 定稿）+ `docs/research/tech-route-research.md`（一手来源调研） |
| 执行方式   | 由 AI Agent 按本计划自主开发，每个阶段有独立可验证的出口条件（DoD）                |
| 工作量约定 | **S** ≤ 0.5 天 ｜ **M** 1~2 天 ｜ **L** 2~4 天（相对值，供排期）                   |
| 优先级约定 | **P0** 阻断性/必须 ｜ **P1** 重要 ｜ **P2** 增强/可选                              |

---

## 0. 计划概述

### 0.1 目标

按 PRD 交付一个可运行于 Windows 服务器的**单二进制代理聚合网关**：Go 控制面 + 内嵌 mihomo 内核 + React 双端 Web + SQLite。四个里程碑 M0→M1→M2→M3，每阶段可独立验收，最终对齐 PRD §9 成功指标与 §10 验收清单。

### 0.2 阶段依赖总览

```mermaid
graph LR
  A[M0 骨架与内核打通] --> B[M1 控制面核心]
  B --> C[M2 双端 Web]
  C --> D[M3 交付打磨]
  B -. 并行 .-> E[T2.0 前端工程初始化]
  E --> C
  D --> F[端到端验收 §9/§10]
```

- **M0 → M1 → M2（主体）串行**：M1 依赖内核可运行，M2 依赖控制面 API。
- **T2.0（前端骨架）可与 M1 并行**：PRD §8 API 契约已定，前端可先行搭壳与联调桩。
- **M3 内部文档任务可与压测并行**。

### 0.3 关键工程约束（来自调研，执行时必须遵守）

1. **热重载走进程内 API**：`executor.ApplyConfig(cfg, force=false)`；**禁止**依赖 HTTP `PUT/PATCH /configs`（embedMode 下被禁用）。需开启 `route.SetEmbedMode(true)`。
2. **启动走 `hub.Parse(configBytes, options...)`**：这是官方库化入口；`main.go` 中改写 `net.DefaultResolver` 的防御代码**不要照抄**。
3. **锁定 mihomo 固定版本**（调研记录跨版本回归先例 issue #2563），升级必须回归测试。
4. **SQLite**：`modernc.org/sqlite`（无 CGO，`CGO_ENABLED=0` 构建）；`PRAGMA journal_mode=WAL` + `busy_timeout` + **单写者队列**。
5. **GEO 数据文件规避**：默认规则只用手写 `SRC-IP-CIDR` / `DOMAIN-SUFFIX` / `IP-CIDR`，不引入 GEOIP/GEOSITE，避免 geodata 文件依赖。
6. **员工端安全**：`/api/nodes` 等员工端点**不得**下发节点地址与协议参数。
7. **Windows 服务**：优先原生 `golang.org/x/sys/windows/svc`；NSSM/WinSW 仅作备选。

### 0.4 环境自检（M0 第一步，开发机）

| 检查项   | 命令                                        | 通过标准  | 安装命令（Windows）                |
| -------- | ------------------------------------------- | --------- | ---------------------------------- |
| Go       | `go version`                                | ≥ 1.22    | `winget install GoLang.Go`         |
| Node/npm | `node -v && npm -v`                         | Node ≥ 18 | `winget install OpenJS.NodeJS.LTS` |
| Git      | `git --version`                             | 存在      | `winget install Git.Git`           |
| 构建验证 | `CGO_ENABLED=0 GOOS=windows go build ./...` | 无报错    | —                                  |

---

## 1. 项目结构与工程约定

### 1.1 目录结构（建议，Agent 可微调）

```
egress-proxy-gateway/
├── docs/
│   ├── PRD.md
│   ├── EXECUTION-PLAN.md
│   └── research/tech-route-research.md
├── cmd/gateway/main.go            # 入口：flags、svc 或前台运行、组装
├── internal/
│   ├── config/                    # config.yaml 解析 + 默认值
│   ├── db/                        # SQLite 打开/WAL/迁移/仓储（7 表）
│   ├── kernel/                    # mihomo 内嵌封装（核心）
│   ├── scheduler/                 # 健康检查/出口探测/订阅更新/清理任务
│   ├── balancer/                  # 智能评分分配引擎
│   ├── session/                   # 会话（源IP→节点）管理
│   ├── rules/                     # 规则链生成
│   ├── scripts/                   # 一键配置脚本生成
│   ├── api/                       # REST handlers + 鉴权中间件
│   ├── audit/                     # 审计日志
│   └── svc/                       # Windows 服务（x/sys/windows/svc）
├── web/                           # React + Vite + shadcn/ui
│   └── src/pages/{employee,admin}
├── config.yaml.example
├── build.ps1                      # 一键构建（前端→embed→exe）
├── install.bat                    # Windows 服务安装/卸载
└── .gitignore                     # data/ web/node_modules web/dist *.exe
```

### 1.2 依赖清单（对应 PRD §13）

- 后端：`github.com/metacubex/mihomo`（锁版本）、`modernc.org/sqlite`、`golang.org/x/crypto`（bcrypt）、`golang.org/x/sys`（svc）、`gopkg.in/yaml.v3`、标准库 `net/http`/`embed`。
- 前端：`vite`、`react`、`react-dom`、`react-router-dom`、`tailwindcss`、`shadcn/ui`（Radix + CVA + clsx + tailwind-merge）、`lucide-react`、`axios`、`typescript`。

### 1.3 代码/提交约定

- 后端导出类型与 PRD §7 字段一一对应；前端类型定义与 PRD §8 响应一一对应。
- 关键模块（balancer/rules/kernel）写清晰中文注释（只描述当下行为，不写演进史）。
- 每个里程碑结束打 tag（`v0.1.0` / `v0.2.0` / `v0.3.0` / `v1.0.0`）。

---

## 2. M0 骨架与内核打通

> **DoD**：`go build` 产出单 `gateway.exe`；员工把系统代理指向 `网关IP:7890` 可正常上外网；重启后配置仍在（SQLite 持久化）。

### 任务

| #    | 任务                       | 工作量 | 优先级 | 依赖       | 说明与关键实现要点                                                                                                                                                                                                                       |
| ---- | -------------------------- | ------ | ------ | ---------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| T0.0 | 环境自检与仓库初始化       | S      | P0     | —          | 按 §0.4 检查/安装工具链；`git init`；建 §1.1 目录；`.gitignore`                                                                                                                                                                          |
| T0.1 | 工程骨架与依赖锁定         | M      | P0     | T0.0       | `go mod init`；引入依赖；**锁定 mihomo 固定版本**（选近期稳定 tag，记录到 `docs/`）；验证 `CGO_ENABLED=0 GOOS=windows go build ./...`                                                                                                    |
| T0.2 | 配置加载                   | S      | P0     | T0.1       | `internal/config`：解析 `config.yaml`（端口 80/7890、controller 地址与 secret、数据目录、健康检查参数、探测目标、日志级别等）+ 默认值 + `config.yaml.example`                                                                            |
| T0.3 | 数据层初始化               | M      | P0     | T0.1       | `internal/db`：打开 SQLite（WAL + busy_timeout + 单写者队列）；版本化迁移建 PRD §7 七张表 + 索引（`audit_logs(ts)`、`nodes(status)`、`sessions(node_id)`）                                                                               |
| T0.4 | 内核封装 `internal/kernel` | L      | P0     | T0.2       | `Start(configBytes)` 经 `hub.Parse`（含 `hub.WithExternalController` / `hub.WithSecret`，开启 `SetEmbedMode(true)`，`log.Subscribe` 接管日志）；`ApplyConfig(cfg, force)` 封装；`Shutdown()`；**不照抄 main.go 的 DefaultResolver 改写** |
| T0.5 | 最小转发链路               | M      | P0     | T0.3, T0.4 | 手动添加单个节点（SS/VMess/Trojan）→ 生成 `proxies` + 最小规则（默认全走该节点 + 内网直连白名单）→ `ApplyConfig(force=false)`；`gateway.exe` 前台运行                                                                                    |
| T0.6 | 版本与回归登记             | S      | P1     | T0.1       | 在 `docs/` 登记所选 mihomo 版本、已知回归（#2563）、升级流程                                                                                                                                                                             |

### M0 验证

1. `CGO_ENABLED=0 GOOS=windows go build -o gateway.exe ./cmd/gateway` 成功，产物单文件。
2. 运行后 `:7890` 监听；系统代理指向 `127.0.0.1:7890`，浏览器可访问外网（可用真实订阅节点或手动节点）。
3. 内网直连规则生效（访问内网地址不走代理）。
4. 重启进程后配置/节点仍在（SQLite）。

---

## 3. M1 控制面核心

> **DoD**：节点状态/延迟/出口 IP 正确；节点失效 ≤30s 自动迁移（S4）；规则热重载 <1s 且存量连接不断（S8）；订阅自动管理；管理员鉴权 + 审计日志；`go test ./...` 全绿。

### 任务

| #     | 任务                             | 工作量 | 优先级 | 依赖             | 说明与关键实现要点                                                                                                                                                                                                                                               |
| ----- | -------------------------------- | ------ | ------ | ---------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| T1.1  | 仓储层完整 CRUD                  | M      | P0     | T0.3             | 七张表的 repository（事务、单写者）；提供查询辅助（按状态筛节点、按节点查会话等）                                                                                                                                                                                |
| T1.2  | 订阅管理                         | M      | P0     | T1.1, T0.4       | 拉取 Clash 订阅（HTTP GET + UA + 超时）→ **复用 mihomo 订阅解析**（`adapter/provider` 的 `ParseProxyProvider` 或 `config.Parse`，不自写解析器）→ 按 `server:port:protocol` 去重入库（source=subscription）；手动/自动（默认 6h）更新；更新失败保留旧数据并记日志 |
| T1.3  | 健康检查 + 出口 IP 探测          | L      | P0     | T1.2, T0.4       | `internal/scheduler` 周期任务（默认 10s，可配）：对每个启用节点经节点 dial 探测目标（多目标轮换 ipify/ifconfig.me/ipinfo.io）→ `latency_ms` + `exit_ip` + 可用性；状态机 online/probing/down（连续失败阈值默认 3，恢复探测成功即回 online）；更新节点表          |
| T1.4  | 连接快照服务                     | M      | P0     | T0.4             | 从 external-controller 取 `/connections` 与 `/traffic`（WS 或轮询）；按源 IP 聚合连接数/上下行/目标；供 balancer 与监控 API 使用；**注意 WS 用 `?token=` 鉴权**                                                                                                  |
| T1.5  | 智能分配引擎 `internal/balancer` | L      | P0     | T1.1, T1.4       | 实现 PRD §4.4 评分公式（α/β/γ 默认 0.40/0.35/0.25，lat 与 conn 归一化）；候选池过滤（enabled & !maintain & online）；分配时机：新员工/失效迁移/手动切换（避开当前，唯一可用时回退）/管理干预；切换限流 30s；**配套单测**（排序、避开当前、边界）                 |
| T1.6  | 会话管理                         | M      | P0     | T1.1             | session CRUD、粘性、`last_seen_at` 更新、24h 过期回收                                                                                                                                                                                                            |
| T1.7  | 规则链生成与热重载               | L      | P0     | T1.5, T1.6, T0.4 | `internal/rules` 按 PRD §4.3 生成：直连白名单 → 管理员规则 → 逐员工 `SRC-IP-CIDR,<ip>,<节点名>` → 兜底；变更合并（debounce ~500ms）→ 先 `ParseWithBytes` 校验 → `ApplyConfig(force=false)`；端口/监听变更用 force=true；**配套单测**（规则顺序/渲染/白名单）     |
| T1.8  | 故障转移                         | M      | P0     | T1.5, T1.7       | 节点失效/禁用/维护/删除 → 其上员工按评分迁移 → 热重载 → 审计；无可用节点时保留并告警                                                                                                                                                                             |
| T1.9  | 管理员鉴权 + 账号                | M      | P0     | T1.1             | bcrypt + session cookie（HttpOnly）+ 中间件（401）；admins CRUD、改密、不可删自身、至少保留一个启用账号                                                                                                                                                          |
| T1.10 | 审计与运行日志                   | M      | P0     | T1.1             | `internal/audit` 写入 `audit_logs`（切换/失效/订阅更新/节点增删改/维护/规则保存/登录/账号/脚本下载/设置变更）；运行日志滚动；30 天清理任务                                                                                                                       |
| T1.11 | API 骨架 + 员工端 API            | M      | P1     | T1.5~T1.10       | 路由框架；员工端端点先实现：`site-config`/`exit-ips`/`nodes`/`current`/`switch`/`proxy-check`/`download-script/{os}`（脚本生成器可先行：.reg/.bat/.command/.sh，正确 Content-Disposition + MIME）                                                                |

### M1 验证

1. 节点状态/延迟/出口 IP 正确（对照真实节点）。
2. 停掉一个节点 → ≤30s 该节点员工全部迁移（S4，脚本可模拟）。
3. 长连接 + 改规则 → <1s 生效且长连接不断（S8）。
4. `go test ./...` 全绿（balancer/rules/去重/状态机单测）。
5. 未登录访问 `/api/admin/*` → 401；登录后可操作；关键操作出现在日志。

---

## 4. M2 双端 Web

> **DoD**：PRD §10 中 E-1~E-7、A-1~A-11 全部通过；前端构建产物内嵌进单 `.exe`。

### 任务

| #    | 任务                     | 工作量 | 优先级 | 依赖                 | 说明与关键实现要点                                                                                                                                                                                                                                                                                      |
| ---- | ------------------------ | ------ | ------ | -------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| T2.0 | 前端工程初始化           | M      | P0     | T0.1（可与 M1 并行） | Vite + React18 + TS + Tailwind + `shadcn/ui init` + lucide-react + react-router + axios；中文文案；员工页/管理页路由壳；API 类型定义对齐 PRD §8                                                                                                                                                         |
| T2.1 | 后端 API 全量            | L      | P0     | M1 完成              | 员工端 7 端点补全 + 管理端全部端点（login/me/stats/subscriptions/nodes/connections/rules/settings/logs/admins 及增删改）；实时连接接口（WS 或轮询，按 ip/node_id 筛选，含上下行速率）；管理端鉴权中间件                                                                                                 |
| T2.2 | 员工端页面               | L      | P0     | T2.0, T2.1           | 状态检测（`exit-ips` 比对 + 探测目标轮换 + 兜底「无法判定」）；三态横幅 + 当前节点 + 连通性测试；教程四 Tab 纯文字（网关 IP 由 `site-config` 注入）；一键脚本（OS 自动匹配 + 手动选择 + 确认弹窗 + SmartScreen/未签名提示）；节点列表（状态/延迟/当前高亮）；手动切换（限流反馈）；连通性测试逐目标结果 |
| T2.3 | 管理端页面               | L      | P0     | T2.0, T2.1           | 登录/会话/布局导航；概览统计卡片；订阅管理；节点管理（协议动态表单 SS/VMess/Trojan）；连接监控（实时 + 筛选 + 流量）；手动干预（切换/维护模式）；规则编辑（textarea + 校验行号提示 + 保存热重载）；系统设置；日志查看（筛选分页）；账号管理                                                             |
| T2.4 | Go embed 集成 + 构建脚本 | S      | P1     | T2.2, T2.3           | `web/dist` → `embed.FS` 内嵌；`build.ps1` 一键构建（前端 build → go build）                                                                                                                                                                                                                             |
| T2.5 | 验收走查                 | M      | P0     | T2.2~T2.4            | 按 PRD §10 逐项执行 E-1~E-7、A-1~A-11，记录结果到 `docs/acceptance-notes.md`                                                                                                                                                                                                                            |

### M2 验证

1. 员工端：未配置代理 → 黄色横幅+教程+脚本；配置后 → 绿色横幅+节点+连通性；探测服务不可达 → 「无法判定」（E-1/E-2/E-7）。
2. 脚本下载三平台内容/文件名/MIME 正确，弹窗与安全提示存在（E-6）。
3. 管理端登录态、订阅/节点/连接/规则/设置/日志/账号全流程可用（A-1~A-11）。
4. `build.ps1` 产出单 `.exe`，双击可访问首页与 `/admin`。

---

## 5. M3 交付打磨

> **DoD**：PRD §9 全部成功指标达成，可交付。

### 任务

| #    | 任务           | 工作量 | 优先级 | 依赖                      | 说明与关键实现要点                                                                                                                                                               |
| ---- | -------------- | ------ | ------ | ------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| T3.1 | Windows 服务化 | M      | P0     | M2 完成                   | `internal/svc` 基于 `x/sys/windows/svc`：install/uninstall/run 子命令；服务运行日志重定向；`install.bat` 一键安装/卸载（参数化路径）；崩溃自动重启（SCM 恢复策略或服务内自监视） |
| T3.2 | 防火墙与 HTTPS | S      | P1     | T3.1                      | 防火墙放行脚本（`netsh advfirewall` 入站 7890/80/443）；HTTPS 可选：自签证书生成脚本 + 配置开启                                                                                  |
| T3.3 | 压测与稳定性   | L      | P0     | M2 完成                   | 并发脚本：模拟 50 源 IP × 5 连接 = 250 并发，24h 稳定性（S5）；端到端 RTT 增量 <20ms（S6）；故障演练（S4/S8/C-5）                                                                |
| T3.4 | 文档           | M      | P1     | M2 完成（可与 T3.3 并行） | 部署文档、用户手册（员工端+管理端）、运维 FAQ（节点全挂/订阅失效/端口占用/SmartScreen/netsh winhttp 与 .reg 差异等）、config.yaml 字段说明                                       |
| T3.5 | 端到端验收报告 | S      | P0     | T3.1~T3.4                 | 汇总 §9 指标 + §10 清单验收记录，产出 `docs/acceptance-report.md`                                                                                                                |

### M3 验证

1. 250 并发 24h 无崩溃/无泄漏（S5）。
2. RTT 增量 <20ms（S6）。
3. 服务自启/崩溃重启通过；防火墙放行后外网访问正常。
4. 全部成功指标（S1~S9）达成并记录。

---

## 6. 横切任务（贯穿全程）

| 任务                      | 说明                                                                                                                  | 工作量 |
| ------------------------- | --------------------------------------------------------------------------------------------------------------------- | ------ |
| mihomo 版本锁定与升级回归 | T0.6 启动；每次升级内核前跑 M1 集成验证（热重载/故障转移）                                                            | S/次   |
| GEO 资产规避              | 规则链只用手写 SRC-IP-CIDR/DOMAIN/IP-CIDR；如未来引入 GEO 规则再处理 geodata 下载                                     | S      |
| 单测与集成测试基线        | `go test ./...` 覆盖：balancer 评分、rules 生成、订阅去重、健康检查状态机、会话过期；集成验证：热重载不断连、故障迁移 | —      |
| 安全清单                  | bcrypt/session HttpOnly/员工端点不下发节点敏感信息/切换限流                                                           | —      |

---

## 7. 里程碑 → PRD 验收映射（总表）

| 里程碑 | 出口条件（DoD）                                           | 对应 PRD 指标/验收              |
| ------ | --------------------------------------------------------- | ------------------------------- |
| M0     | 单 exe；7890 可上外网；重启持久化                         | C-5、S6（基础）                 |
| M1     | 状态/延迟/出口 IP 正确；失效 ≤30s 迁移；热重载 <1s 不断连 | S3、S4、S8、C-1~C-5（除压测项） |
| M2     | E-1~E-7、A-1~A-11 全过                                    | §10 员工端+管理端               |
| M3     | 全部成功指标达成                                          | S1~S9、交付物清单 §15           |

---

## 8. 关键复用与参考（执行时按此检索）

- 内核库化入口：`hub.Parse` / `executor.ApplyConfig(cfg, force)` / `executor.ParseWithBytes` / `route.SetEmbedMode` / `log.Subscribe`（源码：`hub/hub.go`、`hub/executor/executor.go`、`hub/route/server.go`、`hub/route/configs.go`）。
- 实时监控：external-controller `/connections`（WS，`?interval=`、`?token=`）、`/traffic`。
- 订阅解析：`adapter/provider` 的 `ParseProxyProvider`（http/file/inline + base64/Clash YAML + health-check/filter/override）。
- 健康检查参考：`/providers/proxies/:provider/proxies/:node/healthcheck`；出口 IP 需自行经节点 dial 探测（mihomo 不提供）。
- SQLite 并发：WAL + `busy_timeout` + 单写者队列（`modernc.org/sqlite`）。
- Windows 服务：`golang.org/x/sys/windows/svc`（参考 clash-verge-service 先例）。
- 相似项目蓝本（B 计划，仅参考）：`daimon3332/easy-proxies`（sing-box + modernc SQLite 节点池网关）。

# 内网代理聚合网关 (Egress Proxy Gateway)

> 面向企业内网的 **代理聚合网关**：统一订阅入口、智能节点分配、自动故障转移、全功能 Web 管理面板。
> 员工只需把系统代理指向网关，即可自动获得最优节点 —— **零客户端、零门槛、统一运维**。
>
> **One proxy endpoint for your entire team, backed by a managed, auto-failover upstream node pool.**

[![Go](https://img.shields.io/badge/Go-1.26+-00ADD8?logo=go&logoColor=white)](https://go.dev/)
[![License](https://img.shields.io/badge/License-GPL--3.0-blue.svg)](LICENSE)
[![Platform](https://img.shields.io/badge/Platform-Windows-0078D6?logo=windows&logoColor=white)](docs/DEPLOYMENT.md)
[![PRs Welcome](https://img.shields.io/badge/PRs-welcome-brightgreen.svg)](CONTRIBUTING.md)

---

## 目录

- [内网代理聚合网关 (Egress Proxy Gateway)](#内网代理聚合网关-egress-proxy-gateway)
    - [目录](#目录)
    - [背景与定位](#背景与定位)
    - [核心特性](#核心特性)
        - [👤 员工端（`http://网关IP/`，无需登录）](#-员工端http网关ip无需登录)
        - [🛠️ 管理端（`http://网关IP/admin`，需登录）](#️-管理端http网关ipadmin需登录)
        - [⚙️ 引擎能力](#️-引擎能力)
    - [架构](#架构)
    - [快速开始（部署）](#快速开始部署)
        - [环境要求](#环境要求)
        - [三步上线](#三步上线)
    - [从源码构建](#从源码构建)
        - [环境要求](#环境要求-1)
        - [Windows（一键构建）](#windows一键构建)
        - [手动构建](#手动构建)
        - [运行与测试](#运行与测试)
    - [配置说明](#配置说明)
    - [文档](#文档)
    - [技术栈](#技术栈)
    - [目录结构](#目录结构)
    - [参与贡献](#参与贡献)
    - [许可证](#许可证)
    - [致谢](#致谢)

---

## 背景与定位

公司/团队员工访问外网时，传统做法是每台电脑各自维护代理订阅与节点，存在以下痛点：

- **无统一入口**：配置混乱、无人维护；
- **节点质量不可控**：节点失效没人发现、没人切换；
- **无全局视角**：管理员看不到谁在用哪个节点、连接是否健康；
- **上手门槛高**：新员工不知道如何配置系统代理。

本网关运行在内网 **Windows 服务器**上，以**单二进制**交付（Go 控制面 + 内嵌 mihomo 内核 + 内嵌 Web 前端）：

1. **统一入口**：员工仅需将系统代理指向 `网关IP:7890`，无需安装任何客户端；
2. **智能分配**：按「连接数 / 延迟 / 权重」综合评分为每名员工分配最优节点，**允许多人共享同一节点**；
3. **自动故障转移**：实时健康检查，失效节点自动剔除，其上员工自动迁移、连接不断；
4. **全功能管理后台**：订阅 / 节点 / 实时连接 / 规则 / 设置 / 日志 / 账号，浏览器即可完成全部运维。

> 详细产品需求见 [`docs/PRD.md`](docs/PRD.md)，端到端验收结果见 [`docs/acceptance-report.md`](docs/acceptance-report.md)。

---

## 核心特性

### 👤 员工端（`http://网关IP/`，无需登录）

- **代理状态智能检测**：页面自动探测并判断「已连通 / 未连接 / 无法判定」三态；
- **一键配置**：Windows / macOS / Linux 图文教程 + `.reg` / `.bat` / `.command` / `.sh` 一键脚本下载；
- **节点列表**：实时展示节点在线状态、延迟，高亮当前分配节点；
- **手动切换**：一键换到更优节点（30 秒冷却防刷）；
- **连通性测试**：经当前节点测试 Google / GitHub / YouTube 等目标可达性。

### 🛠️ 管理端（`http://网关IP/admin`，需登录）

- **仪表盘**：员工数 / 节点数 / 今日流量 / 活跃连接 / 负载分布；
- **订阅管理**：多订阅源（base64 v2ray URI / Clash YAML / 纯 URI 列表），自动更新 + 手动刷新；
- **节点管理**：7 种协议手动添加（vless / vmess / ss / trojan / hysteria2 / socks5 / http）、维护模式、删除迁移；
- **连接监控**：实时流量（上行/下行速率）按源 IP / 节点筛选，3 秒自动刷新；
- **规则引擎**：Clash 风格 YAML 在线编辑、语法校验、**热重载**（存量连接不断）；
- **系统设置**：健康检查周期、评分权重（α/β/γ）、探测目标等在线修改；
- **审计日志**：登录 / 节点增删改 / 规则变更 / 订阅更新 / 故障转移全程留痕（30 天滚动）；
- **多管理员**：增删账号、重置密码（bcrypt + session）。

### ⚙️ 引擎能力

- **内嵌 mihomo（Clash Meta）内核**：原生支持 VMess / VLESS / Trojan / SS / Hysteria2 等真实协议；
- **智能评分负载均衡**：$\text{score} = \alpha \cdot w_i - \beta \cdot \frac{lat_i}{lat_{max}} - \gamma \cdot \frac{conn_i}{conn_{avg}}$；
- **粘性会话**：员工保持同一节点，不做周期性再平衡，避免体验抖动；
- **规则链**：`内网直连白名单 → 管理员规则 → 员工 SRC-IP 规则 → 兜底`，自上而下首条命中生效；
- **进程内热重载**：`executor.ApplyConfig(force=false)`，修改配置不重启、不中断存量 TCP 连接；
- **SQLite 持久化**：WAL + busy_timeout + 单写者队列，重启后会话 / 节点 / 规则自动恢复。

---

## 架构

```mermaid
graph TB
  subgraph 员工端
    Emp[员工电脑<br/>浏览器 / 系统代理 :7890]
  end

  subgraph 网关服务器 Windows
    Web[Web 服务 :80/:443<br/>React SPA（/ 与 /admin）]
    API[控制面 REST API]
    Core[代理内核 mihomo :7890<br/>HTTP/HTTPS 代理（内嵌 Go 库）]
    Sched[调度器<br/>健康检查 + 出口 IP 探测]
    LB[智能分配引擎<br/>评分 + 会话粘性]
    DB[(SQLite)]
  end

  subgraph 外部世界
    Sub[订阅源<br/>Clash 格式]
    Nodes[节点集群<br/>VMess / Trojan / SS ...]
    Probe[探测服务<br/>api.ipify.org 等]
  end

  Emp -->|系统代理流量| Core
  Emp -->|http://网关IP| Web
  Web --> API
  API --> DB
  API --> Core
  Sched --> Core
  LB --> DB
  Core --> Nodes
  Sched --> Probe
  API --> Sub
```

**数据流**：

1. 员工浏览器访问 `http://网关IP/`（直连 Web，不受代理影响）加载员工端页面；
2. 员工系统代理指向 `网关IP:7890`，外网流量经 mihomo 内核 → 规则链 → 其分配节点 → 外网；
3. 控制面定时经每个节点探测「延迟 + 出口 IP + 可用性」，驱动状态展示与故障转移；
4. 管理员规则 / 节点维护 / 切换等操作 → API → 控制面重新生成 mihomo 配置 → 热重载。

---

## 快速开始（部署）

> 完整部署手册见 [`docs/DEPLOYMENT.md`](docs/DEPLOYMENT.md)，运维 FAQ 见 [`docs/OPS-FAQ.md`](docs/OPS-FAQ.md)。

### 环境要求

| 项目     | 要求                                    |
| -------- | --------------------------------------- |
| 服务器   | Windows Server 2019/2022 或 Win10/11    |
| 运行时   | **无需**安装 Go / Node / 任何运行时     |
| 网关外网 | 可直连外网（拉订阅 / 健康检查 / 探测）  |
| 端口     | 80（Web）、7890（代理）、9090（仅本机） |

### 三步上线

**1. 准备目录**

将 `gateway.exe` 与 `config.yaml`（由 `config.yaml.example` 复制）放在同一目录，例如 `C:\gateway\`。

**2. 修改必要配置**

```yaml
proxy:
    controller_secret: "换成强随机字符串" # 内核控制器密钥，仅本机使用

admin:
    initial_password: "换成强密码" # 仅首次启动创建初始管理员时生效
```

**3. 安装为 Windows 服务（推荐）**

右键 `install.bat` → **以管理员身份运行** → 选择 `1`：

- 自动放行防火墙 80 / 7890；
- 注册服务 `GatewayProxyService`（开机自启 + 崩溃自动重启）；
- 立即启动。

验证：`sc query GatewayProxyService` 状态应为 `RUNNING`。

> 员工浏览器打开 `http://网关IP/` 即可看到配置教程；管理后台 `http://网关IP/admin`，初始账号 `admin`。

---

## 从源码构建

### 环境要求

- **Go** ≥ 1.22（`go version`）
- **Node.js** ≥ 18 + npm（`node -v && npm -v`）
- Windows 构建需 `CGO_ENABLED=0`（SQLite 为纯 Go，无需 CGO）

### Windows（一键构建）

```powershell
powershell -ExecutionPolicy Bypass -File build.ps1
# 产物：gateway.exe（自动完成 前端构建 → Go embed → 单文件）
```

### 手动构建

```bash
# 1. 构建前端（产物由 Go embed 内嵌）
cd web
npm install
npm run build

# 2. 构建后端单文件
cd ..
CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o gateway.exe ./cmd/gateway
```

### 运行与测试

```bash
# 前台运行（开发/调试）
./gateway.exe -config config.yaml

# 生成自签 HTTPS 证书
./gateway.exe -gencert

# 运行单元测试 / 集成测试
go test ./...

# 压测（250 并发快速验证）
powershell -File scripts/stress-test.ps1 -DurationMinutes 1
```

> 前端开发模式：`cd web && npm run dev`（Vite 热更新），后端 `go run ./cmd/gateway`。

---

## 配置说明

所有配置集中在 `config.yaml`（默认值见 [`config.yaml.example`](config.yaml.example)，完整参考见 [`docs/CONFIG-REFERENCE.md`](docs/CONFIG-REFERENCE.md)）。

| 字段段         | 说明                                   | 生效方式   |
| -------------- | -------------------------------------- | ---------- |
| `server`       | Web 监听地址 / 端口 / HTTPS            | 重启服务   |
| `proxy`        | 代理端口 / 内核控制器地址与密钥        | 重启服务   |
| `data_dir`     | 数据目录（SQLite / 日志 / 证书）       | 重启服务   |
| `admin`        | 初始管理员账号密码（仅空表时创建一次） | 重启服务   |
| `balancer`     | 评分权重 α/β/γ、切换冷却               | 后台热重载 |
| `health`       | 健康检查周期 / 超时 / 阈值 / 探测目标  | 后台热重载 |
| `subscription` | 订阅自动更新间隔                       | 重启服务   |
| `session`      | 会话过期回收                           | 重启服务   |
| `log`          | 日志级别 / 保留天数                    | 重启服务   |

---

## 文档

| 文档                                                                           | 说明                                      |
| ------------------------------------------------------------------------------ | ----------------------------------------- |
| [`docs/PRD.md`](docs/PRD.md)                                                   | 项目需求规格书（角色 / 功能 / 验收标准）  |
| [`docs/DEPLOYMENT.md`](docs/DEPLOYMENT.md)                                     | 部署手册（Windows 服务 / 防火墙 / HTTPS） |
| [`docs/USER-GUIDE.md`](docs/USER-GUIDE.md)                                     | 用户手册（员工端 + 管理端）               |
| [`docs/OPS-FAQ.md`](docs/OPS-FAQ.md)                                           | 运维 FAQ（排障 / 演练 / 升级）            |
| [`docs/CONFIG-REFERENCE.md`](docs/CONFIG-REFERENCE.md)                         | config.yaml 配置参考                      |
| [`docs/EXECUTION-PLAN.md`](docs/EXECUTION-PLAN.md)                             | 详细执行计划（M0~M3）                     |
| [`docs/acceptance-report.md`](docs/acceptance-report.md)                       | 端到端验收报告（S1-S9 + E/A/C 清单）      |
| [`docs/research/tech-route-research.md`](docs/research/tech-route-research.md) | 技术路线调研（一手来源）                  |

---

## 技术栈

| 层   | 技术                                                                                                                                              |
| ---- | ------------------------------------------------------------------------------------------------------------------------------------------------- |
| 后端 | Go 1.26+、[mihomo（Clash Meta）](https://github.com/MetaCubeX/mihomo)（内嵌内核）、modernc.org/sqlite（无 CGO）、golang.org/x/sys（Windows 服务） |
| 前端 | Vite + React 18 + TypeScript + shadcn/ui + Tailwind CSS + lucide-react + React Router                                                             |
| 存储 | SQLite（WAL 模式，单文件零依赖）                                                                                                                  |
| 认证 | bcrypt + session cookie（多管理员）                                                                                                               |
| 部署 | 单二进制 + Windows 服务（SCM 自启 / 崩溃重启）+ Go embed 内嵌前端                                                                                 |

---

## 目录结构

```
egress-proxy-gateway/
├── cmd/gateway/           # 入口：flags、Windows 服务、自签证书
├── internal/
│   ├── api/               # REST 接口 + 鉴权中间件（员工端 / 管理端）
│   ├── app/               # 应用编排：订阅/节点/会话/设置/任务
│   ├── audit/             # 审计日志
│   ├── balancer/          # 智能评分分配引擎
│   ├── config/            # config.yaml 解析 + 默认值
│   ├── db/                # SQLite 打开/WAL/迁移/仓储
│   ├── kernel/            # mihomo 内嵌封装（热重载）
│   ├── proxyuri/          # 代理 URI 解析
│   ├── rules/             # 规则链生成
│   ├── scheduler/         # 健康检查 / 订阅更新 / 清理任务
│   ├── scripts/           # 一键配置脚本生成
│   ├── session/           # 会话（源IP→节点）管理
│   └── svc/               # Windows 服务
├── web/                   # React + Vite 前端（构建产物 Go embed）
├── scripts/               # 运维脚本（节点检查 / 压测）
├── docs/                  # 项目文档
├── config.yaml.example    # 配置样例
├── build.ps1              # 一键构建脚本
├── install.bat            # Windows 服务安装/卸载
└── LICENSE                # GPL-3.0
```

---

## 参与贡献

欢迎提交 Issue 与 Pull Request！请先阅读：

- [贡献指南](CONTRIBUTING.md)
- [行为准则](CODE_OF_CONDUCT.md)
- [安全漏洞报告](SECURITY.md)

开发约定（详见 [`docs/EXECUTION-PLAN.md`](docs/EXECUTION-PLAN.md)）：

- 锁定 mihomo 版本升级必须回归测试；
- 关键模块（balancer / rules / kernel）注释只描述当下行为；
- 前端类型定义与 API 响应一一对应。

---

## 许可证

本项目采用 [**GNU General Public License v3.0**](LICENSE)。

Copyright © 2026 Jamcaa Xian

> ⚠️ **许可证合规说明**：本项目以 Go 库形式**内嵌 [mihomo（Clash Meta）](https://github.com/MetaCubeX/mihomo)**（GPL-3.0），因此本项目整体按 GPL-3.0 发布；任何再分发 / 修改必须遵守 GPL-3.0 条款。

---

## 致谢

- [MetaCubeX/mihomo](https://github.com/MetaCubeX/mihomo) —— 内嵌代理内核（GPL-3.0）
- [shadcn/ui](https://ui.shadcn.com/) —— 前端组件
- [Vite](https://vitejs.dev/) / [React](https://react.dev/) / [Tailwind CSS](https://tailwindcss.com/) —— 前端生态
- [modernc.org/sqlite](https://gitlab.com/cznic/sqlite) —— 纯 Go SQLite

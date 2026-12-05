# 内网代理聚合网关 (Egress Proxy Gateway)

> 面向企业内网的 **代理聚合网关**：统一订阅入口、智能节点分配、自动故障转移、全功能 Web 管理面板。
> 员工只需把系统代理指向网关，即可自动获得最优节点 —— **零客户端、零门槛、统一运维**。
>
> **One proxy endpoint for your entire team, backed by a managed, auto-failover upstream node pool.**

[![Go](https://img.shields.io/badge/Go-1.27.4+-00ADD8?logo=go&logoColor=white)](https://go.dev/)
[![License](https://img.shields.io/badge/License-GPL--3.0-blue.svg)](LICENSE)
[![Platform](https://img.shields.io/badge/Platform-Windows-0078D6?logo=windows&logoColor=white)](docs/DEPLOYMENT.md)
[![PRs Welcome](https://img.shields.io/badge/PRs-welcome-brightgreen.svg)](CONTRIBUTING.md)

---

## 目录

- [核心特性](#核心特性)
- [架构](#架构)
- [快速开始](#快速开始部署)
- [从源码构建](#从源码构建)
- [配置说明](#配置说明)
- [文档](#文档)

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
3. **自动故障转移**可用上游变化后重新分配员工。已建立的连接保留原路径，上游失效时由应用重连。
4. **全功能管理后台**：订阅 / 节点 / 实时连接 / 规则 / 设置 / 日志 / 账号，浏览器即可完成全部运维。

> 详细产品需求见 [`docs/PRD.md`](docs/PRD.md)，端到端验收结果见 [`docs/acceptance-report.md`](docs/acceptance-report.md)。

---

## 核心特性

### 员工端

- **代理出口比对**显示浏览器出口与已知节点是否一致，并提供独立的节点连通性测试。
- **一键配置**：Windows / macOS / Linux 图文教程 + `.reg` / `.bat` / `.command` / `.sh` 一键脚本下载；
- **节点列表**：实时展示节点在线状态、延迟，高亮当前分配节点；
- **手动切换**为新连接重新选择健康节点。默认冷却时间为 30 秒，可在系统设置调整。
- **连通性测试**：经当前节点测试 Google / GitHub / YouTube 等目标可达性。

### 管理端

- **仪表盘**：员工数、节点状态、进程累计流量、实时速率和实际连接分布；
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
- **规则链**先校验目的地址，再按显式内网直连、管理员规则、员工分配和兜底策略处理。
- **进程内更新路由**：配置提交后新连接使用新路由，旧连接保留原有的转发路径；
- **SQLite 持久化**采用 WAL、忙等待超时和串行写事务，重启后恢复会话、节点与规则。

---

## 架构

```mermaid
graph TB
  subgraph 员工端
    Emp[员工电脑<br/>浏览器 / 系统代理 :7890]
  end

  subgraph 网关服务器 Windows
    Web[Web 服务（默认 :18080）<br/>React SPA（/ 与 /admin）]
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

1. 员工浏览器访问 `https://网关地址/`（直连 Web，不受代理影响）加载员工端页面；
2. 员工系统代理指向 `网关IP:7890`，外网流量经 mihomo 内核 → 规则链 → 其分配节点 → 外网；
3. 控制面定时经每个节点探测「延迟 + 出口 IP + 可用性」，驱动状态展示与故障转移；
4. 管理员规则 / 节点维护 / 切换等操作 → API → 控制面重新生成 mihomo 配置 → 热重载。

---

## 快速开始（部署）

核对发布资产中的 SHA-256 摘要后，将 `config.yaml.example` 复制为 `config.yaml`。用 `gateway -config config.yaml -reset-admin` 在本机设置管理员密码。运行 `gateway -config config.yaml` 后访问回环地址 `http://127.0.0.1:18080`。Windows 使用 `gateway.exe`。

开放给员工网段前配置 `proxy.client_cidrs` 和管理网段 `server.admin_cidrs`。Web 监听非回环地址时启用 HTTPS。详细步骤、Windows 服务安装和旧版本迁移见 [部署文档](docs/DEPLOYMENT.md)。

## 从源码构建

需要 Go 1.27.4、Node.js 22.12 或更新版本及 npm。前端使用锁文件安装。Windows 可运行 `build.ps1`，其他系统可执行以下命令。

```bash
npm --prefix web ci
npm --prefix web run build
CGO_ENABLED=0 go build -trimpath -o gateway ./cmd/gateway
```

开发时在 Web 目录运行 `npm run dev`。Vite 默认转发到 `127.0.0.1:18080`，可通过 `EGRESS_GATEWAY_DEV_API` 修改。干净检出即可运行 Go 测试，生产二进制在前端编译后嵌入管理页面。

## 开发时验证

提交前在仓库根目录运行本地检查。

```bash
npm --prefix web run verify
```

检查覆盖 Go 测试与静态分析、前端生产构建、依赖漏洞扫描和 Windows、Linux、macOS 的交叉编译。Linux 环境同时运行 Go 竞态检测。发布资产在本地构建、核对后手动上传。 [贡献指南](CONTRIBUTING.md)

## 配置说明

[完整配置样例](config.yaml.example) 和 [配置参考](docs/CONFIG-REFERENCE.md) 描述监听范围、路径、管理员恢复、订阅出站策略以及故障转移。访问 `/readyz` 检查代理与规则是否就绪。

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
| 后端 | Go 1.27.4+、[mihomo（Clash Meta）](https://github.com/MetaCubeX/mihomo)（内嵌内核）、modernc.org/sqlite（无 CGO）、golang.org/x/sys（Windows 服务） |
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

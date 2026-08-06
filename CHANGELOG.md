# 更新日志

本项目遵循 [Keep a Changelog](https://keepachangelog.com/zh-CN/1.1.0/) 与 [语义化版本](https://semver.org/lang/zh-CN/)。

## [Unreleased]

### 变更

- 仓库与 Go module 更名为 `egress-proxy-gateway`，明确定位为**出口代理网关**（原 `intranet-proxy-gateway`，旧地址自动 301 跳转）
- 文档术语统一：「VPN 节点」修正为「代理节点」（节点为 VMess/VLESS/Trojan/SS 等代理协议，非传统 IP 层 VPN）

### 待办

- 24 小时长跑稳定性验证（`scripts/stress-test.ps1 -DurationHours 24`）
- macOS / Linux 一键脚本的真实环境实测
- CI 自动化构建与发布流水线完善

---

## [1.0.0] - 2026-08-07

**首个开源正式版**：端到端验收完成（S1–S9、E-1~E-7、A-1~A-11、C-1~C-5），支持公司/团队生产使用。

### 新增

- 开源化：新增 `LICENSE`（GPL-3.0）、`README.md`、`CHANGELOG.md`、`CONTRIBUTING.md`、`SECURITY.md`、`CODE_OF_CONDUCT.md`
- 规范化：Go module 路径调整为 `github.com/jamcaaxian/egress-proxy-gateway`
- 新增 GitHub Actions 构建工作流（`.github/workflows/build.yml`）

### 修复

- 修复节点被误判全部下线（健康检查与出口 IP 探测解耦，`generate_204` 空响应体不再误判）
- 订阅多 UA 兜底（clash-verge / mihomo / v2rayN），避免机场按 UA 返回拦截页
- 订阅多格式支持：base64(v2ray URI) / Clash YAML / 纯 URI 列表
- Hysteria2 节点导入
- 清理未使用参数（gopls）、移除 tsconfig 废弃 `baseUrl`

### 变更

- 前端样式优化（一键测速按钮、侧边栏固定高度、Apple 风格样式）

### 测试

- 250 并发 × 1min = 119,992 请求 100% 成功（P50 108ms）
- 多源 IP 分配均衡与粘性验证（50 员工 × 5 节点完美均衡）
- 端到端验收报告（S1–S9 + E/A/C 清单）

---

## [0.3.0] - 2026-08-06

**M2：React 双端 Web**

### 新增

- 员工端首页（`/`）：代理状态三态检测、配置教程、一键脚本下载、节点列表、手动切换、连通性测试
- 管理端（`/admin`）：仪表盘 / 订阅管理 / 节点管理 / 连接监控 / 规则管理 / 系统设置 / 日志 / 管理员管理 共 8 页面
- Go `embed` 内嵌前端构建产物，保持单二进制部署
- `build.ps1` 一键构建脚本（前端 → embed → exe）

---

## [0.2.0] - 2026-08-06

**M1：控制面核心**

### 新增

- 健康检查对齐 `gstatic.com/generate_204`
- 故障转移集成测试（节点失效 → 自动迁移）
- 规则热重载验证（50MB 下载中途热重载不断连，`executor.ApplyConfig(force=false)`）

---

## [0.1.0] - 2026-08-06

**M0：骨架与内核打通**

### 新增

- Go 控制面 + 内嵌 mihomo 内核，订阅解析 / 健康检查 / 智能分配 / 会话 / 规则热重载 / 鉴权 / 审计全部打通
- SQLite 持久化（WAL + busy_timeout + 单写者队列），重启后配置与数据恢复
- 单二进制 `gateway.exe`（`CGO_ENABLED=0` 构建）
- `.gitignore` 忽略 `config.yaml`（含订阅凭据 / 密码），仅提交 `config.yaml.example`

[Unreleased]: https://github.com/jamcaaxian/egress-proxy-gateway/compare/v1.0.0...HEAD
[1.0.0]: https://github.com/jamcaaxian/egress-proxy-gateway/releases/tag/v1.0.0
[0.3.0]: https://github.com/jamcaaxian/egress-proxy-gateway/releases/tag/v0.3.0
[0.2.0]: https://github.com/jamcaaxian/egress-proxy-gateway/releases/tag/v0.2.0
[0.1.0]: https://github.com/jamcaaxian/egress-proxy-gateway/releases/tag/v0.1.0

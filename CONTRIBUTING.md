# 贡献指南

感谢你愿意为 **内网代理聚合网关** 贡献代码！请花几分钟阅读以下约定，让协作更顺畅。

## 目录

- [贡献指南](#贡献指南)
    - [目录](#目录)
    - [开发环境](#开发环境)
    - [项目约定](#项目约定)
    - [提交规范](#提交规范)
    - [提交流程](#提交流程)
    - [代码风格](#代码风格)
    - [测试](#测试)
    - [文档](#文档)

---

## 开发环境

| 工具 | 版本要求 | 安装（Windows）                    |
| ---- | -------- | ---------------------------------- |
| Go   | ≥ 1.22   | `winget install GoLang.Go`         |
| Node | ≥ 18     | `winget install OpenJS.NodeJS.LTS` |
| Git  | 任意     | `winget install Git.Git`           |

快速自检：

```bash
go version && node -v && npm -v
CGO_ENABLED=0 go build ./...
```

## 项目约定

- 后端导出类型与 API 响应一一对应；前端类型定义与 API 响应一一对应（见 `docs/PRD.md`）。
- **锁定 mihomo 版本**：内核升级必须回归测试（历史上有跨版本回归先例）。
- 热重载走进程内 `executor.ApplyConfig(cfg, force=false)`，**禁止**依赖 HTTP `PUT/PATCH /configs`（embedMode 下被禁用）。
- 员工端 API 不得下发节点地址与协议参数（安全边界）。
- 界面语言为**中文**。

## 提交规范

使用 [Conventional Commits](https://www.conventionalcommits.org/zh-hans/) 风格，前缀：

| 前缀        | 用途                       |
| ----------- | -------------------------- |
| `feat:`     | 新功能                     |
| `fix:`      | 修复                       |
| `docs:`     | 文档                       |
| `test:`     | 测试                       |
| `chore:`    | 杂项（构建 / 工具 / 依赖） |
| `refactor:` | 重构                       |
| `perf:`     | 性能优化                   |

示例：`feat: 员工端支持自定义测试目标`

## 提交流程

1. **Fork** 本仓库并创建特性分支：`git checkout -b feat/my-feature`
2. 提交你的修改（遵循上方提交规范）
3. **运行全部测试**：`go test ./...`
4. **验证构建**：`CGO_ENABLED=0 go build ./...`
5. 发起 Pull Request，标题使用提交规范前缀，描述中说明：
    - 改动内容与动机
    - 测试结果
    - 关联的 Issue（如有）

## 代码风格

- 后端：`gofmt` / `go vet` 零告警；关键模块（balancer / rules / kernel）写清晰**中文注释**，只描述当下行为，不写演进史。
- 前端：TypeScript 严格模式；组件沿用 `web/src/components/ui/` 下的 shadcn/ui 风格。

## 测试

- 后端：`go test ./...`（balancer / db / proxyuri / app 等已有测试，新增逻辑请尽量补充）。
- 压测：`powershell -File scripts/stress-test.ps1`（250 并发快速验证）。

## 文档

- 用户可见行为变化请同步更新 `docs/` 下的相关文档（DEPLOYMENT / USER-GUIDE / OPS-FAQ / CONFIG-REFERENCE）。
- 版本变更记录到 `CHANGELOG.md`。

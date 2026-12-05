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
    - [发布资产](#发布资产)
    - [文档](#文档)

---

## 开发环境

| 工具 | 版本要求 | 安装（Windows）                    |
| ---- | -------- | ---------------------------------- |
| Go   | 1.27.4   | `winget install GoLang.Go`         |
| Node | ≥ 22.12     | `winget install OpenJS.NodeJS.LTS` |
| Git  | 任意     | `winget install Git.Git`           |

快速自检：

```bash
go version && node -v && npm -v
CGO_ENABLED=0 go build ./...
```

## 项目约定

- 后端导出类型与 API 响应一一对应；前端类型定义与 API 响应一一对应（见 `docs/PRD.md`）。
- **锁定 mihomo 版本**：内核升级必须回归测试（历史上有跨版本回归先例）。
- 配置变更在 SQLite 事务中验证，提交后发布新的路由状态。mihomo 混合代理与适配器在进程中运行。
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
2. 完成修改后运行本地验证 `npm --prefix web run verify`。
3. 提交你的修改，提交信息遵循上方约定。
4. 发起 Pull Request，标题使用提交规范前缀，描述中说明：
    - 改动内容与动机
    - 测试结果
    - 关联的 Issue（如有）

## 代码风格

- 后端：`gofmt` / `go vet` 零告警；关键模块（balancer / rules / kernel）写清晰**中文注释**，只描述当下行为，不写演进史。
- 前端：TypeScript 严格模式；组件沿用 `web/src/components/ui/` 下的 shadcn/ui 风格。

## 测试

- `npm --prefix web run verify` 执行当前系统上的 Go 测试和 `go vet`，安装锁定的前端依赖并编译生产页面，扫描 Go 和 npm 依赖，然后交叉编译 Windows x64、Linux x64、macOS arm64。交叉编译产物写入临时目录，校验嵌入的 Git 提交号和工作树状态后自动清理。
- Linux 或 WSL 上执行本地验证时还会运行 `go test -race`，需要启用 CGO 并安装 C 编译器。Windows 原生测试可在 Windows 上用同一命令执行。
- 迭代时可单独运行 `go test ./...` 或 `npm --prefix web run build`。
- 压测：`powershell -File scripts/stress-test.ps1`（本机代理固定测试上游的基准）。

## 发布资产

在目标标签对应的干净 Git 工作树中通过本地验证，再将发布二进制构建到工作树之外。构建时使用 `-buildvcs=true`，通过 `go version -m` 核对 `vcs.revision` 与目标提交一致，并确认 `vcs.modified=false`。 [源码构建说明](README.md#从源码构建)

为实际上传的二进制生成 `SHA256SUMS.txt`，将两者手动上传到对应的版本发布页。

## 文档

- 用户可见行为变化请同步更新 `docs/` 下的相关文档（DEPLOYMENT / USER-GUIDE / OPS-FAQ / CONFIG-REFERENCE）。
- 版本变更记录到 `CHANGELOG.md`。

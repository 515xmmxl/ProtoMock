# AGENTS.md

## 项目约定

- Go 1.24+ 编写后端与 CLI，Vue 3 + Vite + TypeScript 编写内嵌 Web 管理台。界面文案、文档、注释、提交信息统一使用简体中文。
- 后端分层：`cmd/protomock` 仅做 CLI 与装配；`internal/config` 负责配置结构、默认值与校验；`internal/engine` 负责协议匹配、HTTP/SSE/WebSocket 处理、管理 API 与日志；`internal/tmpl` 负责响应模板；`internal/webui` 负责内嵌静态资源。
- 前端源码在 `web/`，构建产物输出到 `internal/webui/dist/`（已 gitignore）。后端通过 `-tags webui` 嵌入构建产物；不带标签时使用 `internal/webui/placeholder/index.html` 占位页，保证克隆后可直接运行 Go 测试。
- 配置字段同时使用 YAML（`snake_case`）与 JSON，修改结构时需同步 `web/src/types.ts`。

## 构建与测试

- Go 测试（不依赖前端构建）：`go test ./...`
- 静态检查：`go vet ./...`
- 前端构建（类型检查 + 打包）：`cd web && npm ci && npm run build`
- 编译完整单文件程序：`go build -tags webui -o artifacts/protomock ./cmd/protomock`
- Windows 快捷构建：`powershell -ExecutionPolicy Bypass -File build.ps1`

## 发布约定

- 发布只通过 `.github/workflows/release.yml` 手动触发；preflight 只允许在 `515xmmxl/ProtoMock` 运行，自动创建 `vX.Y.Z` 标签并发布，版本号必须递增，不要手工覆盖已有 Release。
- 产物：三平台压缩包（Windows 内置 `protomock.exe`）、Linux `.deb`、`checksums.txt`、Windows Inno Setup 安装包 `ProtoMock-Setup-x.y.z-win-x64.exe`（发布前在 Windows runner 构建，随 Release 一起上传）、GHCR 多架构 Docker 镜像。
- 提交信息遵循 Conventional Commits：`type(scope): 中文描述`。发布说明仅汇总 `feat`/`fix`/`perf`/`refactor`/`style`/`build` 类型（`docs`/`test`/`ci`/`chore` 已过滤）。
- 版本号通过 `-ldflags -X github.com/515xmmxl/ProtoMock/internal/version.Version=...` 注入。

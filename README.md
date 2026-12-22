# ProtoMock

本地优先、单文件分发的 **HTTP / HTTPS / WebSocket / SSE** 协议模拟器。配置好路径与响应，就能直接用 Postman、curl、浏览器或任意 WebSocket 客户端调通接口，并内置 Web 管理台查看实时请求日志。

## 功能特性

- **HTTP / HTTPS**：方法、路径参数 `{id}`、查询参数/请求头/请求体包含匹配、状态码、响应头、延迟、多路由顺序匹配、CORS 预检
- **WebSocket / WSS**：连接后主动推送、收到消息按规则回复（精确匹配或 `*` 通配）、原样回显、延迟
- **SSE**：配置事件名、数据、推送间隔与次数，自动 flush 流式输出
- **响应模板**：`{{path "id"}}`、`{{query "k"}}`、`{{header "X-Token"}}`、`{{body}}`、`{{uuid}}`、`{{now "15:04:05"}}`、`{{randomInt 1 100}}`、`{{randomString 8}}` 等
- **Web 管理台**：可视化编辑路由、查看实时 HTTP/SSE/WebSocket 日志、保存后热生效
- **配置即代码**：YAML 项目文件可提交 Git；管理台保存自动写回；未配置证书时自动生成自签 HTTPS/WSS 证书
- **开箱即用**：单二进制无运行时依赖，支持 Windows / macOS / Linux 与 Docker

## 快速开始

### 下载安装

从 [Releases](https://github.com/515xmmxl/ProtoMock/releases) 下载：

| 平台 | 产物 | 说明 |
| --- | --- | --- |
| Windows | `ProtoMock-Setup-x.y.z-win-x64.exe` | 安装包，创建开始菜单/桌面快捷方式 |
| Windows | `ProtoMock_x.y.z_windows_x86_64.zip` | 绿色版，解压得到单文件 `protomock.exe` |
| macOS | `ProtoMock_x.y.z_darwin_arm64.tar.gz` / `darwin_x86_64.tar.gz` | 解压后运行 `./protomock` |
| Linux | `ProtoMock_x.y.z_linux_x86_64.tar.gz` / `linux_arm64.tar.gz`、`protomock_*.deb` | 解压运行或 `dpkg -i` 安装 |
| Docker | `ghcr.io/515xmmxl/protomock:latest` | 多架构（amd64 / arm64）镜像 |

Windows 安装包或绿色版启动后会读取本地配置（不存在时自动在用户配置目录生成示例配置），并在默认浏览器打开管理台；模拟服务默认监听 `127.0.0.1:3000`，管理台默认 `127.0.0.1:3100`。

### 命令行

```bash
protomock                              # 启动服务（当前目录有 protomock.yaml 则使用，否则使用用户配置目录）
protomock -c ./protomock.yaml          # 指定配置文件
protomock init -c ./protomock.yaml     # 生成带示例路由的配置文件
protomock --mock-port 4000 --admin-port 4100 --open=false
protomock version
```

配置文件查找顺序：`--config` 指定路径 → 当前目录 `protomock.yaml` → 用户配置目录 `ProtoMock/protomock.yaml`（如 Windows 的 `%APPDATA%\ProtoMock\protomock.yaml`）。指定路径不存在时自动生成示例配置，便于快速启动。

### 用 Postman / curl 调通

以默认示例配置为例（HTTP 端口 `3000`）：

```bash
# 基础 GET（JSON 响应，内含模板变量）
curl http://127.0.0.1:3000/api/hello

# 路径参数 + 查询参数匹配
curl "http://127.0.0.1:3000/api/users/42?verbose=1"

# POST 命中需要请求头与请求体包含 "name"
curl -X POST http://127.0.0.1:3000/api/users \
  -H "X-Mode: admin" -H "Content-Type: application/json" \
  -d '{"name":"demo"}'

# SSE 流式推送（持续 5 条，每秒一条）
curl -N http://127.0.0.1:3000/api/events
```

WebSocket 地址为 `ws://127.0.0.1:3000/ws`：连接后收到欢迎消息，发送 `ping` 返回 `pong`，其他消息原样回显。

Postman 中直接新建请求指向 `http://127.0.0.1:3000/...` 即可；WebSocket 请求指向 `ws://127.0.0.1:3000/ws`。

### Docker

```bash
docker run --rm -p 3000:3000 -p 3100:3100 \
  -v "$PWD/data:/data" \
  ghcr.io/515xmmxl/protomock:latest
```

容器内默认配置路径为 `/data/protomock.yaml`（首次启动自动生成示例配置）；也可以挂载自己的配置文件：

```bash
docker run --rm -p 3000:3000 -p 3100:3100 \
  -v "$PWD/protomock.yaml:/data/protomock.yaml" \
  ghcr.io/515xmmxl/protomock:latest
```

## 配置说明

完整示例见 [examples/protomock.yaml](examples/protomock.yaml)，管理台的“服务设置”与“模拟路由”页面保存后会写回同一份文件。

```yaml
version: 1

server:
  host: 127.0.0.1        # 监听地址；共享给局域网改为 0.0.0.0
  mock_port: 3000        # 模拟服务端口
  admin_port: 3100       # 管理台端口
  cors: true             # 自动处理 OPTIONS 预检并附加 CORS 响应头
  tls:
    enabled: false       # 启用后模拟服务为 HTTPS / WSS
    cert_file: ""        # 留空时自动生成自签证书
    key_file: ""

routes:
  - id: user-detail
    name: 用户详情
    protocol: http       # http | sse | websocket
    method: GET          # HTTP 方法，* 表示任意方法；SSE 仅支持 GET
    path: /api/users/{id}
    match:               # 可选匹配条件，全部满足才命中
      query:
        verbose: "1"
      headers:
        X-Token: abc
      body_contains: '"name"'
    response:
      status: 200
      headers:
        Content-Type: application/json; charset=utf-8
      delay_ms: 0
      body: |
        {"id":"{{path "id"}}","name":"{{randomString 6}}"}

  - id: sse-events
    name: 事件流
    protocol: sse
    method: GET
    path: /api/events
    sse:
      events:
        - id: "1"                        # 可选，支持模板
          event: message
          data: '{"seq": {{seq}}}'       # {{seq}} 为事件序号（从 1 开始）
          interval_ms: 1000              # 与下一条事件之间的间隔
          count: 5                       # 发送次数，默认 1

  - id: ws-echo
    name: WebSocket 服务
    protocol: websocket
    path: /ws
    websocket:
      on_connect:                        # 连接建立后主动推送
        - delay_ms: 0
          send: '{"type":"welcome"}'
      on_message:                        # 收到消息后按顺序匹配，仅应用第一条
        - match: ping                    # 精确匹配文本，* 表示任意消息
          delay_ms: 0
          send: '{"type":"pong","echo":"{{message}}"}'
          echo: false                    # true 时把原消息回显给客户端
        - match: "*"
          echo: true
```

### 字段与行为

- **路由匹配顺序**：按配置顺序依次匹配协议、方法、路径、`match` 条件，第一条命中生效；未命中返回 `404 {"error":"未匹配到模拟路由",...}`。
- **路径参数**：`/api/users/{id}` 中的 `{id}` 匹配单个路径段，可在模板中用 `{{path "id"}}` 取值。
- **响应头模板**：响应头的值同样支持模板变量；响应体非空且未设置 `Content-Type` 时默认 `application/json; charset=utf-8`。
- **SSE**：`count` 缺省为 1，`interval_ms` 缺省为 0（立即发送下一条）；事件 `data`、`event`、`id` 均支持模板。
- **WebSocket**：未配置 `on_message` 时默认原样回显任意消息；`on_message` 中每条规则必须提供 `send` 或 `echo`；只应用第一条命中的规则。
- **配置文件**：管理台修改“监听地址 / 端口 / TLS”会保存并在重启后生效；修改路由、匹配条件与 CORS 立即热生效。“从文件重新加载”可重新读取磁盘上的 YAML。
- **HTTPS / WSS**：`tls.enabled: true` 且未提供证书时，每次启动生成自签证书（含 `localhost`、`127.0.0.1`），客户端需忽略证书校验；正式环境建议配置 `cert_file` / `key_file`。

### 模板变量

| 写法 | 说明 |
| --- | --- |
| `{{path "id"}}` | 路径参数值 |
| `{{query "key"}}` | 查询参数第一个值 |
| `{{header "X-Token"}}` | 请求头（名称不区分大小写） |
| `{{body}}` | 请求体原文 |
| `{{message}}` | WebSocket 收到的消息原文 |
| `{{seq}}` | SSE 事件序号（从 1 开始） |
| `{{uuid}}` | 随机 UUID v4 |
| `{{timestamp}}` | 当前 Unix 时间戳（秒） |
| `{{now}}` / `{{now "2006-01-02 15:04:05"}}` | 当前时间，默认 RFC3339，支持 Go 时间格式 |
| `{{randomInt 1 100}}` | 指定区间随机整数（含边界） |
| `{{randomString 8}}` | 指定长度随机字母数字字符串 |
| `{{upper "abc"}}` / `{{lower "ABC"}}` | 大小写转换 |

## Web 管理台

启动后访问 `http://127.0.0.1:3100`：

- **模拟路由**：左侧路由列表，右侧按协议编辑名称、方法、路径、匹配条件、HTTP 响应 / SSE 事件 / WebSocket 规则，顶部一键保存并热生效
- **请求日志**：实时展示 HTTP、SSE、WebSocket 记录，支持按协议筛选、关键词搜索、点击展开请求头/请求体/响应详情，最多保留最近 500 条
- **服务设置**：修改监听地址、端口、CORS、TLS，查看运行信息与快速验证命令

管理接口（供脚本或调试使用）：

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| `GET` | `/api/health` | 运行状态、版本、模拟/管理台地址、配置文件路径 |
| `GET` | `/api/config` | 读取当前配置 |
| `PUT` | `/api/config` | 保存并应用配置（JSON，写回 YAML；返回 `warnings`） |
| `POST` | `/api/reload` | 从配置文件重新加载 |
| `GET` | `/api/logs` | 最近 500 条日志（新的在前） |
| `DELETE` | `/api/logs` | 清空日志 |
| `GET` | `/api/logs/stream` | 日志实时 SSE 流 |

管理接口默认监听 `127.0.0.1`，并拒绝非本机 `Origin` 的跨站请求。

## 开发

环境：Go 1.26+、Node.js 20+。

```bash
# 仅运行 Go 测试（无需构建前端）
go test ./...
go vet ./...

# 构建管理台（输出到 internal/webui/dist）
cd web && npm ci && npm run build && cd ..

# 编译内嵌完整管理台的单文件程序
go build -tags webui -o artifacts/protomock ./cmd/protomock

# Windows 一键构建
powershell -ExecutionPolicy Bypass -File build.ps1

# 前端开发模式（先将后端启动在 3100 端口，/api 已配置代理）
cd web && npm run dev
```

不带 `-tags webui` 编译时使用 `internal/webui/placeholder/index.html` 占位页，方便直接跑 Go 测试。

项目结构：

```text
cmd/protomock/           CLI 入口（serve 默认命令、init、version）
internal/config/         配置结构、默认值、校验与 YAML 读写
internal/engine/         协议匹配引擎、HTTP/SSE/WebSocket 处理、管理 API、日志
internal/tmpl/           响应模板函数
internal/webui/          内嵌前端资源（占位页与构建产物切换）
internal/openbrowser/    启动后打开默认浏览器
web/                     Vue 3 + Vite + TypeScript 管理台源码
examples/                示例配置
packaging/windows/       Inno Setup 安装包脚本
.github/workflows/       CI 与自动发布流水线
```

## 自动发布

发布由 GitHub Actions 手动触发（`.github/workflows/release.yml`）：

1. 在 Actions 页面选择“发布版本”，可选填写版本号（`v0.1.0` 或 `0.1.0`）；留空自动在最新稳定版基础上递增补丁号，首次发布为 `0.1.0`
2. `prepare` 校验仓库为 `515xmmxl/ProtoMock`、版本格式、版本号递增且标签未使用
3. `test` 构建前端并运行 `go vet`、`go test`
4. `windows-installer` 预先用 Inno Setup 生成 `ProtoMock-Setup-x.y.z-win-x64.exe` 并作为构建产物传给发布任务
5. `release` 自动打 tag 并执行 GoReleaser，创建 GitHub Release 并上传压缩包、`.deb`、Windows 安装包与 `checksums.txt`
6. `docker` 构建并推送多架构镜像到 `ghcr.io/515xmmxl/protomock`

提交信息遵循 Conventional Commits（`type(scope): 中文描述`），更新说明按 `feat`/`fix`/`perf`/`refactor`/`style`/`build` 分类展示。

## 路线图

- 路由多响应与状态流转（按次数/顺序返回不同响应）
- 代理转发与录制回放、OpenAPI / HAR 导入
- 文件响应、更多内建数据生成器
- gRPC、MQTT、TCP/UDP 等协议扩展
- 可选原生桌面壳（Wails 复用同一套 Web 管理台）

## 许可证

[MIT](LICENSE)

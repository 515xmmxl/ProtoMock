# ProtoMock

本地优先、单文件分发的 **HTTP / HTTPS / WebSocket / SSE / MQTT / S7** 协议模拟器。配置好路径与响应，就能直接用 Postman、curl、浏览器、WebSocket、MQTT 或 S7 客户端调通接口与 PLC 采集链路，并内置 Web 管理台查看实时请求日志。

## 功能特性

- **HTTP / HTTPS**：方法、路径参数 `{id}`、路径通配 `*` / 末尾 `**`、`match.path_regex` 正则匹配、查询参数/请求头/JSON 字段（`match.json`）/请求体包含匹配、状态码、响应头、延迟、多路由顺序匹配、CORS 预检；响应体支持内联模板或引用本地文件流式返回（`response.body_file`）；支持 `responses` 按次数返回不同响应（状态流转）、`drop` 延迟后断开连接（模拟超时/网络异常）、`proxy` 转发到上游
- **WebSocket / WSS**：连接后主动推送与周期定时推送（支持次数上限或持续推送）、收到消息按规则回复（精确匹配、`*` 通配、`match_regex` 正则、`match_json` JSON 字段匹配）、原样回显、延迟、递增序号与时间模板
- **MQTT / MQTTS**：每个项目可选开启独立内嵌 MQTT Broker（默认端口 `1883`，默认匿名连接，可配置用户名密码与主题 ACL），多客户端按主题正常转发；支持连接后主动/定时推送、客户端订阅命中后推送（退订或断开即停）、收到客户端发布后按主题通配自动回复，支持 QoS 0/1/2、Retain 与 `{{seq}}`、`{{topic}}`、`{{payload}}`、`{{json}}` 等模板变量；管理台内置调试发布
- **S7 / S7comm**：每个项目可选开启内嵌西门子 S7 服务端模拟（纯 Go 实现，经典 S7comm 绝对地址访问，ISO-on-TCP，默认端口 `102`），支持 I / Q / M / V / DB 区内存读写、区块地址范围与只读权限、常见数据类型（bool、byte、int16/uint16、int32/uint32、float32、float64、定长 string、bytes）及固定初始值持久化；可把区块定义放入独立 `memory_file`；管理台可查看并写入实时内存、按需保存为初始值
- **SSE**：配置事件名、数据、推送间隔与次数，自动 flush 流式输出
- **项目管理**：一个 ProtoMock 进程可同时运行多个项目，每个项目独立配置监听地址、端口、CORS 与 TLS，路由支持启用/停用；首次启动默认包含“演示项目”及 5 条示例路由；支持从 OpenAPI（JSON/YAML）与 HAR 文件导入生成路由
- **响应模板**：`{{path "id"}}`、`{{query "k"}}`、`{{header "X-Token"}}`、`{{body}}`、`{{json "id"}}`、`{{lookup "fixtures/users.json" "id" "1"}}`、`{{uuid}}`、`{{now "15:04:05"}}`、`{{randomInt 1 100}}`、`{{randomString 8}}` 等，并支持 `with` / `if` / `else` 组合按入参返回不同内容
- **Web 管理台**：可视化切换项目与编辑路由（支持路由搜索/协议筛选、未保存修改提示、保存前字段级校验、配置修改后自动热重载）、查看实时 HTTP/SSE/WebSocket/MQTT 日志（项目/结果/协议筛选、复制为 curl、导出 JSON、一键保存为路由）；保存后立即热生效（含端口与 TLS 变更，无需重启）；内置中文使用说明与新版本检查提示（优先 Gitee 镜像源）
- **配置即代码**：YAML 项目文件可提交 Git；管理台保存自动写回；旧版 v1 配置自动迁移为项目制 v2；未配置证书时自动生成自签 HTTPS/WSS 证书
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

Windows 安装包或绿色版启动后会读取本地配置（不存在时自动在用户配置目录生成示例配置），并在默认浏览器打开管理台；模拟服务默认监听 `127.0.0.1:3000`，管理台默认 `127.0.0.1:3100`。首次启动默认创建“演示项目”，内置 5 条示例路由（Hello、路径参数查询、POST 请求体参数查询、SSE、WebSocket）。

### 命令行

```bash
protomock                              # 启动服务（当前目录有 protomock.yaml 则使用，否则使用用户配置目录）
protomock -c ./protomock.yaml          # 指定配置文件
protomock init -c ./protomock.yaml     # 生成带示例路由和 fixtures/users.json 的配置文件
protomock validate -c ./protomock.yaml # 仅校验配置文件是否合法，不启动服务
protomock --mock-port 4000 --admin-port 4100 --open=false
protomock version
```

配置文件查找顺序：`--config` 指定路径 → 当前目录 `protomock.yaml` → 用户配置目录 `ProtoMock/protomock.yaml`（如 Windows 的 `%APPDATA%\ProtoMock\protomock.yaml`）。指定路径不存在时自动生成示例配置，便于快速启动。

命令行参数覆盖规则：`--host` 同时覆盖管理台与所有项目的监听地址；`--mock-port` 覆盖首个项目的模拟端口；`--admin-port` 覆盖管理台端口。

### 用 Postman / curl 调通

以默认示例配置为例（HTTP 端口 `3000`）：

```bash
# 基础 GET（JSON 响应，内含模板变量）
curl http://127.0.0.1:3000/api/hello

# 路径参数：根据 id 返回不同用户（1/2/3，其他 id 返回未找到提示）
curl http://127.0.0.1:3000/api/users/1

# POST 请求体参数查询：JSON 请求体中 id 为 1/2/3 时返回不同用户
curl -X POST http://127.0.0.1:3000/api/users/query \
  -H "Content-Type: application/json" \
  -d '{"id": 2}'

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
docker run --rm -p 3000:3000 -p 3100:3100 -p 1883:1883 \
  -v "$PWD/data:/data" \
  ghcr.io/515xmmxl/protomock:latest
```

容器内默认配置路径为 `/data/protomock.yaml`（首次启动自动生成示例配置）；也可以挂载自己的配置文件（启用 MQTT 时需映射对应端口，默认 `1883`；启用 S7 时需映射对应端口，默认 `102`，非 root 运行时可改用高端口）：

```bash
docker run --rm -p 3000:3000 -p 3100:3100 -p 1883:1883 \
  -v "$PWD/protomock.yaml:/data/protomock.yaml" \
  ghcr.io/515xmmxl/protomock:latest
```

## 配置说明

完整示例见 [examples/protomock.yaml](examples/protomock.yaml)（示例数据文件见 [examples/fixtures/users.json](examples/fixtures/users.json)），管理台的“模拟路由”（含项目设置）与“服务设置”页面保存后会写回同一份文件。使用 `protomock init` 或首次启动生成配置时，会在配置文件同级目录自动生成示例数据文件 `fixtures/users.json`；旧版 `version: 1` 配置（顶层 `server` / `routes`）会在启动或重新加载时自动迁移为项目制 `version: 2`，下次保存时写回 v2 格式。

```yaml
version: 2

admin:
  host: 127.0.0.1        # 管理台监听地址
  admin_port: 3100       # 管理台端口

projects:
  - id: demo             # 项目唯一 ID
    name: 演示项目
    host: 127.0.0.1      # 项目模拟监听地址；共享给局域网改为 0.0.0.0
    mock_port: 3000      # 项目模拟端口；不同项目之间不能冲突
    cors: true           # 自动处理 OPTIONS 预检并附加 CORS 响应头
    tls:
      enabled: false     # 启用后该项目的模拟服务为 HTTPS / WSS / MQTTS
      cert_file: ""      # 留空时自动生成自签证书
      key_file: ""
    mqtt:                # 可选：项目级内嵌 MQTT Broker，默认未启用
      enabled: false
      port: 1883         # 不能与管理台、项目模拟端口或其他 MQTT 端口冲突
      on_connect:        # 连接建立后主动/定时推送
        - topic: device/demo/status
          interval_ms: 1000
          count: 0       # 0 表示持续推送到连接断开
          payload: '{"seq":{{seq}},"time":"{{now "15:04:05"}}"}'
      on_subscribe:      # 客户端订阅命中后推送，退订/断开即停
        - match: device/+/telemetry
          topic: '{{topic}}'
          interval_ms: 1000
          count: 0
          payload: '{"seq":{{seq}},"value":{{randomInt 1 100}}}'
      on_publish:        # 收到客户端发布后按主题通配自动回复
        - match: device/+/cmd
          topic: '{{topic}}/ack'
          payload: '{"ok":true,"cmd":"{{json "cmd"}}"}'
    s7:                  # 可选：项目级 S7 服务端模拟，默认未启用
      enabled: false
      port: 102          # ISO-on-TCP 端口，不能与管理台、HTTP、MQTT 端口冲突
      rack: 0
      slot: 1
      pdu_size: 480      # 协商 PDU 上限（240-960）
      memory_file: ""    # 可选：独立内存文件（顶层 blocks:），与 blocks 二选一
      blocks:
        - area: I        # I / Q / M / V / DB；V 固定映射为 DB1
          size: 64
          access: readwrite   # readwrite | readonly
          values:
            - { offset: 0, bit: 0, type: bool, value: true }
        - area: DB
          db: 1
          size: 256
          values:
            - { offset: 0, type: float32, value: 12.5 }      # DB1.DBD0
            - { offset: 4, type: int16, value: 100 }         # DB1.DBW4
            - { offset: 6, type: string, length: 16, value: "MOCK-01" }
    routes:
      - id: user-detail
        name: 用户详情
        protocol: http       # http | sse | websocket
        method: GET          # HTTP 方法，* 表示任意方法；SSE 仅支持 GET
        path: /api/users/{id}
        disabled: false      # 设为 true 可停用该路由：保留配置但不参与匹配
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
          # body_file: fixtures/users.json  # 也可读取本地文件，与 body 二选一
          body: |
            {{with lookup "fixtures/users.json" "id" (path "id")}}{{.}}{{else}}{"id":"{{path "id"}}","error":"用户不存在"}{{end}}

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
          on_connect:                        # 连接建立后主动推送（支持单次延迟或周期定时推送）
            - delay_ms: 0
              send: '{"type":"welcome"}'
            - interval_ms: 1000              # 大于 0 时启用周期推送；为 0 时仅延迟发送一次
              delay_ms: 0                    # 周期推送的首次延迟（0 表示立即发第一条），后续每隔 interval_ms 发送
              count: 0                       # 推送次数，0 表示持续推送到连接断开
              send: '{"seq":{{seq}},"time":"{{now "15:04:05"}}"}'
          on_message:                        # 收到消息后按顺序匹配，仅应用第一条
            - match: ping                    # 精确匹配文本，* 表示任意消息
              delay_ms: 0
              send: '{"type":"pong","echo":"{{message}}"}'
              echo: false                    # true 时把原消息回显给客户端
            - match: "*"
              echo: true
```

一个进程可以配置多个项目：每个项目各自监听独立的 `host:mock_port` 并拥有自己的路由列表，互不影响。管理台“服务设置 → 配置导入 / 导出”可导出当前配置为 YAML 分享给同事或另一台电脑，对方导入后立即生效。

### 字段与行为

- **项目与监听**：每个项目独立监听 `host:mock_port`；项目之间以及与管理台之间不能使用冲突的监听地址与端口（同端口且同 host，或任一方为 `0.0.0.0` / `::` 视为冲突）。
- **路由匹配顺序**：按配置顺序依次匹配协议、方法、路径、`match` 条件，第一条命中生效；`disabled: true` 的路由保留配置但不参与匹配；未命中返回 `404 {"error":"未匹配到模拟路由",...}`。浏览器访问模拟接口时自动发起的 `GET /favicon.ico` 请求在未显式配置对应路由时静默返回 204，不写入请求日志；显式配置 `/favicon.ico` 路由时按正常路由匹配。
- **路径参数与通配**：`/api/users/{id}` 中的 `{id}` 匹配单个路径段，可在模板中用 `{{path "id"}}` 取值；路径段 `*` 匹配任意单个路径段，位于末尾的 `**` 匹配其后的任意路径（`/api/**` 匹配 `/api/` 下的路径）；配置 `match.path_regex` 后使用正则匹配完整路径并忽略路径模板。
- **匹配条件扩展**：`match.json` 按 JSON 字段路径（支持 `user.id` 嵌套）精确匹配请求体中的值，全部满足才命中；`match.query`、`match.headers`、`match.json`、`match.body_contains` 同时配置时需全部满足。
- **多响应与状态流转**：`responses` 非空时按顺序替代 `response` 返回，每项 `count` 为返回次数（默认 1），全部用完后重复最后一项；例如前两次返回 202、之后返回 200。每个变体使用自身的响应头，不继承默认 `response` 的响应头。多响应计数保存在内存中，配置重新加载或服务重启后重置。`response.drop: true` 在延迟后直接断开连接，用于模拟超时或网络异常。
- **请求体上限**：路由匹配、模板渲染与代理转发使用的请求体最多读取 1MB，超出部分会被截断；超大响应内容请使用 `response.body_file`。
- **代理转发**：`proxy: http://127.0.0.1:8080` 将命中路由的请求转发到上游并记录上游响应（与本地响应/多响应互斥，本地 `delay_ms` 仍生效）。
- **HTTP 日志上限**：`log_limit` 可配置内存日志保留条数（默认 `500`，范围 1-10000），保存后立即生效。
- **配置自动热重载**：手工编辑配置文件保存后会自动检测并热重载（管理台保存不会重复触发）；重载失败时保留当前配置并输出警告日志。管理台会定时检查配置版本：页面没有未保存修改时自动刷新配置；有未保存修改时提示外部变更，保存前需确认，避免旧配置覆盖外部修改。
- **响应头模板**：响应头的值同样支持模板变量；响应体非空且未设置 `Content-Type` 时默认 `application/json; charset=utf-8`。
- **文件响应**：`response.body_file` 可指定本地文件，内容原样流式返回且不参与模板渲染；相对路径按配置文件所在目录解析，也支持绝对路径；与 `response.body` 不能同时配置；未设置 `Content-Type` 时按扩展名推断；修改文件后下次请求立即生效；文件缺失时保存/导入会返回警告，请求返回明确的 500 错误。
- **SSE**：`count` 缺省为 1，`interval_ms` 缺省为 0（立即发送下一条）；事件 `data`、`event`、`id` 均支持模板。
- **WebSocket**：模拟地址为 `ws://`（开启 TLS 为 `wss://`）。`on_connect` 中 `interval_ms` 为 0 时按 `delay_ms` 延迟发送一次；`interval_ms > 0` 时周期推送，`count` 为 0 表示持续推送到连接断开，周期推送在后台独立运行，不阻塞客户端消息处理。省略 `on_message` 字段时默认原样回显任意消息；显式配置 `on_message: []` 表示不回复客户端消息；规则中必须提供 `send` 或 `echo`，只应用第一条命中的规则。规则可用 `match_regex` 按正则匹配消息（优先于精确匹配）、用 `match_json` 按 JSON 字段路径精确匹配消息（需全部满足）。
- **MQTT**：每个项目可选开启独立端口的 MQTT Broker（地址 `mqtt://host:port`，开启项目 TLS 为 `mqtts://`，默认端口 `1883`，默认匿名连接，客户端之间按主题正常转发）。配置 `username` / `password` 后客户端需使用相同凭据连接（密码明文保存在配置文件中，请勿将含密码的配置提交到公开仓库）；`acl.publish` / `acl.subscribe` 可限制允许发布/订阅的主题过滤器（留空不限制，订阅过滤器需完全落在允许范围内）。`on_connect`、`on_subscribe`、`on_publish` 规则均支持 `topic`（目标主题，支持 `{{topic}}` 等模板）、`qos`（0/1/2）、`retain`、`payload`；推送规则支持 `delay_ms`、`interval_ms`（0 表示只发一次）、`count`（0 表示持续推送）。`on_subscribe.match` 与 `on_publish.match` 支持 MQTT 主题通配符 `+` / `#`；`on_publish` 可用 `payload_contains` 进一步过滤载荷，按顺序应用**所有**命中的规则。订阅触发的推送在退订或断开后立即停止；MQTT 规则与认证配置变更保存后热生效，已连接的客户端重连后按新规则执行。管理台“调试发布”发布消息时也会按当前配置应用命中的 `on_publish` 自动回复规则。
- **S7**：每个项目可选开启独立端口的经典 S7comm 服务端（连接地址为 `host:port`，默认端口 `102`），支持 TPKT/COTP 连接与 Setup Communication、Read Var / Write Var 多变量读写、I（PE，`0x81`）/ Q（PA，`0x82`）/ M（MK，`0x83`）/ DB（`0x84`）区、V 区映射 DB1，以及位、字节、字、双字、浮点等常见传输尺寸。区块通过 `blocks` 定义 `area`、`db`（仅 DB/V）、`start`、`size`、`access`（`readonly` 时拒绝写入并返回 S7 访问拒绝码）；`values` 定义类型化固定初始值，`offset` 为相对区块起始的字节偏移，多字节数值按 S7 大端编码，字段区间不能重叠；`string` 为定长原始字节（非 S7 STRING 头），`bytes` 使用十六进制字符串，`bool` 使用 `offset` + `bit`。管理台“S7 服务”支持批量导入测点：可直接粘贴 Excel 表格或上传 CSV/TXT/JSON，列格式为 `地址,类型,初始值,长度`（支持表头、多列忽略、`DB1.DBD0` / `DB1.DBX0.0` / `M0.0` / `MW6` / `IW2` / `V0.0` 等地址写法），未定义区块会自动创建并按 16 字节对齐扩展。支持导出/导入 memory_file 标准格式的 YAML/JSON：导出当前（含未保存修改的）区块定义为 `s7-memory-<project>.yaml` / `.json`，可直接作为 `memory_file` 使用，也可通过“导入配置”重新导入并覆盖当前项目全部区块（导入前会二次确认；若原配置使用 `memory_file` 会一并清空该路径）。也可用 `memory_file` 指向独立 YAML/JSON 文件（顶层 `blocks:`，相对路径基于配置文件所在目录，与内联 `blocks` 互斥），修改文件后保存/重载生效。运行时客户端或管理台写入只改内存，不覆盖配置初始值；管理台“保存初始值”再保存并应用后持久化。仅支持经典 S7comm 绝对地址访问（S7-1200/1500 需使用非优化 DB），不支持 S7comm-plus 符号寻址、程序下载与 SZL 查询；端口 102 在 Linux/容器内绑定需要 root 或 `CAP_NET_BIND_SERVICE`，可改用高端口。高频读取日志会按连接采样限流（500ms 内合并次数）。
- **保存与热生效**：管理台修改路由、匹配条件、启停状态、CORS、项目监听地址/端口或 TLS 后保存立即生效并写回 YAML（含监听器热重绑与失败回滚），无需重启进程；管理台自身的监听地址/端口变更也会自动切换并提示页面跳转。“从文件重新加载”会丢弃未保存修改，重新读取磁盘上的 YAML 并应用；手工编辑配置文件保存后也会自动热重载。
- **HTTPS / WSS**：按项目启用 `tls.enabled: true` 且未提供证书时，启动或保存时生成自签证书（含 `localhost`、`127.0.0.1`），客户端需忽略证书校验；正式环境建议配置 `cert_file` / `key_file`，相对路径按配置文件所在目录解析（与响应文件一致），也支持绝对路径。

### 模板变量

| 写法 | 说明 |
| --- | --- |
| `{{path "id"}}` | 路径参数值 |
| `{{query "key"}}` | 查询参数第一个值 |
| `{{header "X-Token"}}` | 请求头（名称不区分大小写） |
| `{{body}}` | 请求体原文 |
| `{{json "id"}}` | 请求体 JSON 字段文本值（支持 `user.id` 嵌套路径，缺失或非法 JSON 返回空） |
| `{{lookup "fixtures/users.json" "id" "1"}}` | 在 JSON 数组数据文件中按字段查找第一条匹配记录并返回其 JSON；未找到返回空；相对路径按配置文件所在目录解析 |
| `{{message}}` | WebSocket 收到的消息原文；MQTT 中为收到的消息载荷 |
| `{{topic}}` | MQTT 主题：主题模板中为订阅主题或收到的原主题，内容模板中为本次发布的目标主题 |
| `{{payload}}` | MQTT 收到的消息载荷原文 |
| `{{seq}}` | SSE 事件序号，或 WebSocket / MQTT 主动推送与回复序号（各自按推送任务或连接从 1 开始递增） |
| `{{uuid}}` | 随机 UUID v4 |
| `{{timestamp}}` | 当前 Unix 时间戳（秒） |
| `{{now}}` / `{{now "2006-01-02 15:04:05"}}` | 当前时间，默认 RFC3339，支持 Go 时间格式 |
| `{{randomInt 1 100}}` | 指定区间随机整数（含边界） |
| `{{randomString 8}}` | 指定长度随机字母数字字符串 |
| `{{upper "abc"}}` / `{{lower "ABC"}}` | 大小写转换 |

模板基于 Go `text/template`，可用 `with` 配合 `lookup` 按入参查询 JSON 数据文件，未找到时走 `else` 分支：

```gotemplate
{{with lookup "fixtures/users.json" "id" (path "id")}}{{.}}{{else}}{"id":"{{path "id"}}","error":"用户不存在"}{{end}}
```

- 数据文件为 JSON 数组，每个元素是一个对象；`lookup` 按指定字段对比字符串值，返回第一条匹配记录的原始 JSON（保留字段顺序）。
- 字段支持 `profile.name` 这类嵌套路径；也支持按 `{{json "id"}}` 等请求体参数查询。
- 数据文件修改后下次请求立即生效；文件缺失或不是合法 JSON 数组时返回模板渲染错误。
- 也支持 `if` / `else` / `eq` 等 Go 模板内置语法按入参返回不同数据；`examples/protomock.yaml` 中的“用户详情（路径参数）”和“POST 按请求体参数查询”已演示 `lookup` 写法。

## Web 管理台

启动后访问 `http://127.0.0.1:3100`：

- **模拟路由**：左侧切换/新建项目并可进入“项目设置”（名称、监听地址、端口、CORS、TLS）、“MQTT 服务”（启用开关、MQTT 端口、用户名密码与主题 ACL、连接/订阅推送与自动回复规则、调试发布）或“S7 服务”（启用开关、端口、Rack/Slot/PDU、CPUID 标识、内存区块与字段初始值、独立 memory_file、实时内存查看与写入）；路由列表支持搜索与协议筛选，可导入 OpenAPI（JSON/YAML）或 HAR 文件生成路由，新增路由后可用开关启用/停用，拖拽左侧手柄调整匹配顺序（筛选状态下暂停拖拽）。右侧按协议编辑名称、方法、路径、匹配条件、HTTP 响应（含多响应、断连、代理转发）/ SSE 事件 / WebSocket 规则，顶部可复制当前路由、将当前路由移动到其他项目；模拟地址支持一键复制；顶部一键保存并立即生效；有未保存修改时顶部与保存按钮旁会提示，保存前自动做字段级校验并列出错误
- **请求日志**：实时展示 HTTP、SSE、WebSocket、MQTT、S7 记录（含所属项目），支持按协议、项目、结果（成功/失败/未命中）筛选、关键词搜索、分页浏览（每页 50 条）与点击展开请求头/请求体/响应详情；展开后可复制为 curl、导出 JSON，HTTP 记录可一键“保存为路由”生成路由草稿；仅保存在内存中，默认保留最近 500 条（`log_limit` 可调），重启或清空后释放，不写入磁盘
- **服务设置**：修改管理台监听地址与端口、日志保留条数（保存后自动切换/生效），查看版本、管理台地址、配置文件、各项目模拟地址与快速验证命令，支持从文件重新加载以及配置导入 / 导出（YAML）
- **使用说明**：内置中文快速上手、项目与路由、模板变量、配置文件示例与常见问题
- **更新检查**：打开管理台时自动查询 Gitee / GitHub Releases 最新稳定版本（优先 Gitee 镜像，当前源缺少匹配平台的安装包时再回退 GitHub），发现新版本在页面顶部提示下载与更新说明；左下角可手动“检查更新”

管理接口（供脚本或调试使用）：

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| `GET` | `/api/health` | 运行状态、版本、管理台地址、配置文件路径、各项目模拟地址（`projects`） |
| `GET` | `/api/config` | 读取当前配置 |
| `PUT` | `/api/config` | 保存并应用配置（JSON，写回 YAML；返回 `warnings`、`admin_url`、`admin_changed`） |
| `POST` | `/api/config/import` | 导入 YAML 配置文本并立即应用（兼容旧版 v1 自动迁移） |
| `POST` | `/api/config/export` | 将提交的配置 JSON 导出为 YAML 文本 |
| `POST` | `/api/reload` | 从配置文件重新加载并应用 |
| `POST` | `/api/import/routes?format=openapi\|har` | 解析 OpenAPI / HAR 文件文本并返回路由草稿（不修改配置） |
| `POST` | `/api/mqtt/publish` | 向指定项目的 MQTT Broker 发布一条调试消息 |
| `GET` | `/api/s7/memory?project_id=...` | 查看指定项目 S7 实时内存区块与字段值 |
| `POST` | `/api/s7/write` | 写入指定项目 S7 运行时内存字段（`project_id`、`block`、`field`、`value`） |
| `POST` | `/api/s7/export` | 将 S7 区块定义导出为 memory_file 格式 YAML/JSON（`project_id`、`format`、可选 `blocks` 或 `memory_file`） |
| `POST` | `/api/s7/parse-memory` | 解析并校验 YAML/JSON 格式 S7 内存配置文本，返回规范化后的 `blocks` |
| `GET` | `/api/logs` | 最近 500 条日志（新的在前，含 `project_id` / `project_name`） |
| `DELETE` | `/api/logs` | 清空日志 |
| `GET` | `/api/logs/stream` | 日志实时 SSE 流 |
| `GET` | `/api/update-check` | 检查最新版本（`?force=1` 忽略缓存重新查询） |

管理接口默认监听 `127.0.0.1`，并拒绝非本机 `Origin` 的跨站请求。

### 更新与升级

- 管理台打开时会自动请求最新稳定版本，优先查询 Gitee Releases，失败时回退 GitHub Releases（服务端缓存 6 小时；开发版本 `dev` 跳过检查；离线或接口不可用时静默忽略），发现新版本后在页面顶部提示，并提供下载/更新说明链接；侧边栏左下角“检查更新”可手动刷新。
- 默认按当前系统与架构从 Release 资产中选择下载地址（Windows 优先选择安装包），未匹配到时回退到 Release 页面。
- ProtoMock 不会自动下载并静默安装更新。Windows 用户下载新的 `ProtoMock-Setup-x.y.z-win-x64.exe` 后直接运行即可覆盖升级（安装包 `AppId` 不变，配置位于用户配置目录 `%APPDATA%\ProtoMock` 不会丢失）；macOS / Linux / Docker 请按对应产物手动更新。
- 旧版本程序本身不包含更新检查逻辑，不会主动提示新版本；需要手动安装一次包含更新检查功能的版本，之后的新版本才会在管理台提示。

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
internal/engine/         协议匹配引擎、HTTP/SSE/WebSocket/MQTT/S7 处理、管理 API、日志
internal/s7/             纯 Go S7comm 服务端协议内核与内存模型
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

- 更完整的录制回放（代理录制自动生成路由）
- 更多内建数据生成器
- gRPC、TCP/UDP 等协议扩展
- 可选原生桌面壳（Wails 复用同一套 Web 管理台）

## 许可证

[MIT](LICENSE)

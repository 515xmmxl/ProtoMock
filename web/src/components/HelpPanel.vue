<template>
  <section class="panel help-panel" v-pre>
    <div class="panel-header">
      <div>
        <h2>使用说明</h2>
        <p class="muted">ProtoMock 快速上手、项目与路由概念、模板变量与常见问题。</p>
      </div>
    </div>

    <div class="help-grid">
      <div class="card help-card">
        <h3>快速开始</h3>
        <ol>
          <li>启动 ProtoMock 后会自动打开管理台（默认 <code>http://127.0.0.1:3100</code>）。</li>
          <li>
            首次启动会生成配置文件 <code>protomock.yaml</code> 和示例数据文件 <code>fixtures/users.json</code>，并创建“演示项目”（默认
            <code>http://127.0.0.1:3000</code>），内置 Hello、用户详情（路径参数）、POST 按请求体参数查询、SSE 事件流、WebSocket
            回显五条示例路由。
          </li>
          <li>
            项目左侧“MQTT 服务”可开启内嵌 MQTT Broker（默认端口 <code>1883</code>，开启 TLS 后为 <code>mqtts://</code>），
            配置连接后推送、订阅后推送与收到发布自动回复；演示项目默认未启用，可随时开启。
          </li>
          <li>
            在顶部地址栏、路由编辑区或项目设置中点击“复制”即可复制模拟地址，然后在 Postman、curl 或浏览器中直接请求。
          </li>
          <li>示例：<code>curl http://127.0.0.1:3000/api/hello</code></li>
          <li>
            POST 查询示例：<code>curl -X POST http://127.0.0.1:3000/api/users/query -H "Content-Type: application/json" -d '{"id": 2}'</code>
          </li>
        </ol>
      </div>

      <div class="card help-card">
        <h3>项目与路由</h3>
        <ul>
          <li>
            <strong>项目</strong>是一组共享监听地址与端口的路由。每个项目可独立设置 host、mock_port、CORS 与 TLS（HTTPS/WSS）；
            不同项目不能使用冲突的监听地址与端口。
          </li>
          <li>管理台默认监听 <code>127.0.0.1:3100</code>，全局只有一套监听配置，在“服务设置”中修改。</li>
          <li>路由按列表顺序依次匹配协议、方法、路径与匹配条件，第一条命中生效；未命中返回 404。</li>
          <li>路由列表右侧的开关用于启用/停用：停用后保留配置但不参与匹配，重新打开并保存即可恢复。</li>
          <li>
            路由列表左侧手柄可拖拽调整匹配顺序；路由编辑区顶部“移动到项目…”可将当前路由移动到其他项目（保存并应用后生效）；
            顶部“复制路由”可快速复制当前路由并插入到其后。
          </li>
          <li>
            路径模板 <code>/api/users/{id}</code> 中的 <code>{id}</code> 匹配单个路径段，可在响应中通过
            <code>{{path "id"}}</code> 取值；路径段 <code>*</code> 匹配任意单段、末尾 <code>**</code> 匹配其后任意路径，也可以配置
            <code>match.path_regex</code> 使用正则匹配完整路径。
          </li>
          <li>
            匹配条件支持查询参数、请求头、请求体 JSON 字段（<code>match.json</code>，支持 <code>user.id</code> 嵌套路径）与请求体包含文本；
            路由列表支持搜索与协议筛选，并可导入 OpenAPI（JSON/YAML）或 HAR 文件生成路由草稿（保存后生效）。
          </li>
          <li>
            HTTP 响应支持“按次数返回不同响应”（多响应状态流转）、延迟后直接断开连接（模拟超时/网络异常）以及代理转发到上游地址。
          </li>
        </ul>
      </div>

      <div class="card help-card">
        <h3>保存、生效与重新加载</h3>
        <ul>
          <li>
            <strong>保存并应用</strong>：把当前配置写入 YAML 并立即生效。路由、匹配条件、启停状态、CORS、项目监听地址/端口与 TLS
            变更都会自动热生效，无需重启进程。
          </li>
          <li>
            修改管理台地址或端口：保存后服务自动切换监听；若新地址可用，页面会提示并跳转到新管理台地址。若端口被占用或配置校验失败，
            会返回错误并保留原有服务与监听。
          </li>
          <li>
            <strong>从文件重新加载</strong>：丢弃管理台当前未保存的修改，重新读取磁盘上的 YAML 配置并立即应用；
            手工编辑并保存配置文件后，服务也会自动检测变更并热重载。管理台会定时检查配置版本：没有未保存修改时自动刷新配置，有未保存修改时会提示外部变更并在保存前确认，避免旧配置覆盖外部修改。
          </li>
          <li>
            存在未保存修改时，顶部标题与保存按钮旁会显示“有未保存修改”提示，关闭或刷新页面会弹出确认；点击“保存并应用”前会自动校验配置并在页面上方列出错误项。
          </li>
          <li>
            旧版 <code>version: 1</code> 配置（顶层 <code>server</code> / <code>routes</code>）会在启动或重新加载时自动迁移为项目制
            <code>version: 2</code>，下次保存时写回 v2 格式。
          </li>
        </ul>
      </div>

      <div class="card help-card">
        <h3>协议支持</h3>
        <ul>
          <li>
            <strong>HTTP</strong>：设置状态码、响应头、延迟与响应体；内联响应体支持模板，响应体非空且未设置 Content-Type
            时默认 <code>application/json; charset=utf-8</code>；也可在响应体来源中选择“本地文件”直接流式返回本地 JSON
            等文件内容。
          </li>
          <li>
            <strong>SSE</strong>：仅支持 GET；配置事件名、数据、间隔与次数，访问路径即建立 <code>text/event-stream</code> 流并逐条推送。
          </li>
          <li>
            <strong>WebSocket</strong>：支持连接后主动推送与周期定时推送（间隔、次数可配，次数 0 持续推送）、收到消息按顺序匹配第一条规则回复（精确匹配、
            <code>*</code> 通配、<code>match_regex</code> 正则匹配或 <code>match_json</code> JSON 字段匹配，删空规则则不回复）、回显原消息与延迟；模拟地址为
            <code>ws://</code>（开启 TLS 为 <code>wss://</code>）。
          </li>
          <li>
            <strong>MQTT</strong>：每个项目可开启独立 MQTT Broker（默认端口 <code>1883</code>，开启 TLS 为 <code>mqtts://</code>），
            默认匿名连接，也可配置用户名密码与允许发布/订阅的主题 ACL；支持连接后定时推送、客户端订阅命中后推送（退订/断开即停）、收到客户端发布后按主题通配自动回复，
            并支持 QoS、Retain 与模板变量；页面底部“调试发布”可直接向 Broker 发布消息验证订阅端是否收到，并触发命中的自动回复规则。
          </li>
          <li>
            <strong>S7</strong>：每个项目可开启独立端口的经典 S7comm 服务端（默认端口 <code>102</code>，ISO-on-TCP），支持 I / Q / M / V / DB
            区内存读写、区块地址范围与只读权限、常见数据类型（bool、byte、int16/uint16、int32/uint32、float32、float64、定长 string、bytes）与固定初始值；V
            区映射 DB1，支持独立 <code>memory_file</code> 保存区块定义；仅支持经典 S7comm 绝对地址访问，不支持 S7comm-plus 符号寻址与 SZL 查询；端口 102
            在 Linux/容器中绑定可能需要权限，可改用高端口。
          </li>
        </ul>
      </div>

      <div class="card help-card help-wide">
        <h3>响应模板变量</h3>
        <table class="help-table">
          <thead>
            <tr>
              <th>写法</th>
              <th>说明</th>
            </tr>
          </thead>
          <tbody>
            <tr><td><code>{{path "id"}}</code></td><td>路径参数值</td></tr>
            <tr><td><code>{{query "key"}}</code></td><td>查询参数第一个值</td></tr>
            <tr><td><code>{{header "X-Token"}}</code></td><td>请求头（名称不区分大小写）</td></tr>
            <tr><td><code>{{body}}</code></td><td>请求体原文</td></tr>
            <tr><td><code>{{json "id"}}</code></td><td>请求体 JSON 字段文本值（支持 user.id 嵌套路径）</td></tr>
            <tr><td><code>{{lookup "fixtures/users.json" "id" "1"}}</code></td><td>在 JSON 数组数据文件中按字段查找第一条匹配记录并返回其 JSON（未找到返回空）</td></tr>
            <tr><td><code>{{message}}</code></td><td>WebSocket 收到的消息原文；MQTT 中为收到的消息载荷</td></tr>
            <tr><td><code>{{topic}}</code></td><td>MQTT 主题：主题模板中为订阅主题或收到的原主题，内容模板中为本次发布的目标主题</td></tr>
            <tr><td><code>{{payload}}</code></td><td>MQTT 收到的消息载荷原文</td></tr>
            <tr><td><code>{{seq}}</code></td><td>SSE 事件序号，或 WebSocket / MQTT 主动推送与回复序号（各自从 1 开始递增）</td></tr>
            <tr><td><code>{{uuid}}</code></td><td>随机 UUID v4</td></tr>
            <tr><td><code>{{timestamp}}</code></td><td>当前 Unix 时间戳（秒）</td></tr>
            <tr><td><code>{{now}}</code> / <code>{{now "2006-01-02 15:04:05"}}</code></td><td>当前时间，默认 RFC3339，支持 Go 时间格式</td></tr>
            <tr><td><code>{{randomInt 1 100}}</code></td><td>指定区间随机整数（含边界）</td></tr>
            <tr><td><code>{{randomString 8}}</code></td><td>指定长度随机字母数字字符串</td></tr>
            <tr><td><code>{{upper "abc"}}</code> / <code>{{lower "ABC"}}</code></td><td>大小写转换</td></tr>
          </tbody>
        </table>
        <p class="help-note">
          模板基于 Go text/template，可用 <code>with</code> 配合 <code>lookup</code> 按入参查询 JSON 数据文件，未找到时走
          <code>else</code> 分支，例如：<code>{{with lookup "fixtures/users.json" "id" (path "id")}}{{.}}{{else}}{"error":"用户不存在"}{{end}}</code>。
          lookup 的相对路径按配置文件所在目录解析，数据文件为 JSON 数组，修改后下次请求立即生效；文件缺失或格式非法时返回模板错误。
          示例路由“用户详情（路径参数）”和“POST 按请求体参数查询”已使用该方式。
        </p>
      </div>

      <div class="card help-card help-wide">
        <h3>配置文件示例（version 2）</h3>
        <pre class="help-code">version: 2

admin:
  host: 127.0.0.1          # 管理台监听地址
  admin_port: 3100         # 管理台端口

projects:
  - id: demo
    name: 演示项目
    host: 127.0.0.1        # 项目模拟监听地址；共享给局域网改为 0.0.0.0
    mock_port: 3000        # 项目模拟端口，不同项目不能冲突
    cors: true
    tls:
      enabled: false
      cert_file: ""        # 留空时自动生成自签证书
      key_file: ""
    routes:
      - id: hello
        name: 示例：Hello
        protocol: http     # http | sse | websocket
        method: GET        # HTTP 方法，* 表示任意方法；SSE 仅支持 GET
        path: /api/hello
        # disabled: true   # 设为 true 可停用该路由
        response:
          status: 200
          headers:
            Content-Type: application/json; charset=utf-8
          body: '{"message":"hello"}'</pre>
      </div>

      <div class="card help-card help-wide">
        <h3>常见问题</h3>
        <dl class="help-faq">
          <dt>请求一直返回 404？</dt>
          <dd>
            先确认请求端口与项目端口一致，再检查路由的方法、路径与匹配条件是否满足，以及路由开关是否已启用；
            “请求日志”页可以查看未命中的请求详情。
          </dd>
          <dt>保存时提示端口冲突或监听失败？</dt>
          <dd>
            每个项目、管理台以及各项目的 MQTT 服务不能使用相同的监听地址与端口。请调整端口后重新保存；保存失败不会破坏当前正在运行的监听。
          </dd>
          <dt>启用 TLS 后客户端报证书错误？</dt>
          <dd>
            未配置证书文件时会自动生成仅用于本地联调的自签证书，curl 请加 <code>-k</code>；也可以在项目设置中填写正式的证书与私钥。
          </dd>
          <dt>为什么管理台只能本机访问？</dt>
          <dd>管理接口默认拒绝非本机来源的跨站请求，仅用于本机开发调试；模拟服务本身可按项目配置监听地址共享给局域网。</dd>
          <dt>改动端口或 TLS 后需要重启吗？</dt>
          <dd>不需要。保存并应用后会自动热重绑监听；只有进程被手动退出时才需要重新启动程序。</dd>
          <dt>请求日志保存在哪里？需要定时清理吗？</dt>
          <dd>
            请求日志只保存在内存中，默认保留最近 500 条（可在“服务设置”中调整保留条数上限），不写入磁盘；重启程序或点击“清空日志”后释放，无需定时清理。
            管理台每页显示 50 条并支持按协议、项目、结果筛选、搜索与暂停实时刷新；展开记录后可复制为 curl 或导出 JSON，HTTP 记录可一键“保存为路由”。
          </dd>
          <dt>响应 JSON 很大，粘贴到管理台会卡？</dt>
          <dd>
            可以把 JSON 保存为本地文件，在路由编辑器的“响应体来源”选择“本地文件”并填写文件路径（相对配置文件所在目录或绝对路径）。
            文件内容会直接流式返回，不会加载进管理台编辑框，也不受配置接口 4MB 限制；文件修改后下次请求立即生效。文件模式不做模板渲染，
            分享配置时需要连同引用的文件一起分享；文件缺失时保存会给出警告，请求会返回明确的 500 错误。
          </dd>
          <dt>如何检查新版本？</dt>
          <dd>
            管理台打开时会自动查询最新稳定版本：优先使用 Gitee 镜像源，当前源缺少匹配当前平台的安装包时再回退 GitHub（离线时静默忽略），
            有新版本会在页面顶部提示；也可以点击左下角的“检查更新”手动刷新。ProtoMock 不会自动静默安装更新，请通过提示中的链接下载新版本并手动安装，
            配置保存在用户配置目录，覆盖安装不会丢失。
          </dd>
          <dt>如何把配置分享给同事或另一台电脑？</dt>
          <dd>
            配置保存在本机 YAML 文件里，不会自动同步。可以在“服务设置 → 配置导入 / 导出”中导出 YAML 文件发给对方，
            对方导入后即可使用；也可以直接把该文件作为启动配置（<code>protomock -c protomock.yaml</code>）。
            如果希望团队共用同一个模拟服务，可由一台机器或 Docker 运行实例并监听 <code>0.0.0.0</code>，成员访问模拟地址即可
            （管理台仅允许本机访问）。
          </dd>
        </dl>
      </div>
    </div>
  </section>
</template>

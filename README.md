# requests-go

对标 Python [`curl_cffi`](https://github.com/lexiforest/curl_cffi) 的 Go 爬虫请求库。
HTTP 栈不是 Go `net/http`，而是通过 cgo 链接
[rust-curl-impersonate](../rust-curl-impersonate) 的 C ABI（ABI v6）：
真实浏览器的 TLS ClientHello、HTTP/2 SETTINGS/窗口、伪头顺序、头部顺序都由 native
层生成，Go 层只负责参数编码、会话状态、流式读取和错误分类。

```
应用代码
  └── requests（本包：Session / Option / Response / 错误体系）
        └── internal/rci（cgo 绑定）
              └── librust_curl_impersonate_ffi.so（ABI v6，360 个 profile）
```

## 特性

- **浏览器指纹**：48 个 curl-impersonate 预设 + 内置指纹库，共 360 个可选
  profile；默认 `chrome150`。支持按请求切换 profile、JA3/Akamai/Perk 覆盖。
- **curl_cffi 风格 API**：`requests.Get/Post/...` 一次性请求；
  `NewSession` + `Session.Get/Post/...` 复用连接池、Cookie jar、代理和默认头。
- **完整请求能力**：query 参数、有序多值 header、Cookie、JSON/form/multipart、
  `io.Reader` 上传、Basic Auth、HTTP/HTTPS/SOCKS 代理、超时、重定向策略、
  TLS 校验、CA/客户端证书、HTTP/1.1 与 HTTP/2 选择（HTTP/3 用
  `WithHTTPVersion("v3")`/`WithHTTP3Route`，流式见 `HTTP3Do`）、压缩自动解码。
- **流式响应**：`WithStream(true)` + `IterContent`/`IterLines`/`Reader`，
  背压由 channel 传递；`Close` 会真正终止 native 传输。
- **WebSocket**：`Session.WSConnect`（`Recv` 拉取）与 `WSConnectHandlers` +
  `Run`（curl_cffi 的 `run_forever` 回调模式），文本/二进制/ping/pong/close
  与握手参数（子协议、Bearer、Cookie、header）齐全。
- **其它协议**：FTP/FTPS（`FTPGet`）、SMTP/IMAP/POP3/LDAP/MQTT/RTSP
  （`ProtocolRun`）、原始 TLS 流（`TLSConnect`，可自定义 SNI/ALPN）、
  HTTP/3 QUIC（普通请求走 `WithHTTPVersion("v3")`/`WithHTTP3Route`，
  分块回调走 `HTTP3Do`）。
- **异步请求**：`Session.Start` 在 native 自己的线程上跑请求，`Poll`/`Wait`
  取结果，`Terminate` 可取消。
- **指纹细调**：约 50 个 `extra_fp` 选项（cipher/曲线/sigalgs/扩展顺序、
  HTTP/2 SETTINGS 与伪头顺序、QUIC 传输参数、GREASE/ALPS/PSK 等）。
- **类型化错误**：`errors.Is(err, requests.ErrTimeout)` 等哨兵错误，附带
  `*RequestError{Kind, Code, URL, Method}`；未知 profile 会给出最接近的名字。
- **Context**：取消会触发 native `terminate`，阻塞中的请求立即返回。
- **CLI**：`cmd/requests-go` 是 curl 风格的命令行客户端，也用于手工联调。

## 安装

native 库必须能被链接器找到。本仓库的 Linux x86_64 目录已带一份 release
构建；其它平台/重新构建：

```sh
./scripts/install-native.sh          # 从 ../rust-curl-impersonate 的 target/ 复制
RCI_LIB=/path/to/librust_curl_impersonate_ffi.so ./scripts/install-native.sh
```

然后：

```sh
go build ./...
go test ./tests
```

运行时 rpath 指向 `libs/<os>-<arch>/`，源码目录内运行不需要
`LD_LIBRARY_PATH`。细节见 [`libs/README.md`](libs/README.md)。

## 快速开始

一次性请求：

```go
package main

import (
    "fmt"
    "log"

    "github.com/cc11001100/crawler-requests/requests-go"
)

func main() {
    resp, err := requests.Get("https://tls.peet.ws/api/all",
        requests.WithImpersonate("chrome150"),
        requests.WithQuery("source", "requests-go"),
        requests.WithHeader("Accept-Language", "zh-CN,zh;q=0.9"),
    )
    if err != nil {
        log.Fatal(err)
    }
    defer resp.Close()

    fmt.Println(resp.Status, resp.HTTPVersion, resp.Elapsed)
    fmt.Println(resp.Header("Content-Type"))

    var payload map[string]any
    if err := resp.JSON(&payload); err != nil {
        log.Fatal(err)
    }
    fmt.Println(payload["tls"].(map[string]any)["ja4"])
}
```

会话（Cookie、连接池、默认头/参数/认证）：

```go
session, err := requests.NewSession(
    requests.WithImpersonate("chrome136"),
    requests.WithTimeout(15*time.Second),
    requests.WithHeader("Accept-Language", "en-US,en;q=0.9"),
    requests.WithCookie("seed", "1"),
)
if err != nil {
    log.Fatal(err)
}
defer session.Close()

if _, err := session.Get("https://example.com/login"); err != nil { // 种下 Set-Cookie
    log.Fatal(err)
}
jar, err := session.Cookies()
if err != nil {
    log.Fatal(err)
}
fmt.Println(jar.Get("session"))

resp, err := session.Post("https://example.com/api",
    requests.WithJSON(map[string]any{"hello": "world"}),
    requests.WithHeader("X-Request-Id", "42"),
)
```

上传与 multipart：

```go
resp, err := requests.Post("https://example.com/upload",
    requests.WithFile(requests.FormValue("note", "hello")),
    requests.WithFile(requests.FilePath("file", "/tmp/report.pdf")),
    requests.WithFile(requests.FileBytes("thumb", "a.bin", data)),
)
```

流式下载：

```go
resp, err := requests.Get("https://example.com/big.csv", requests.WithStream(true))
if err != nil {
    log.Fatal(err)
}
defer resp.Close()

lines := resp.IterLines() // 迭代器要在循环外创建一次
for {
    line, err := lines.Next()
    if err == io.EOF {
        break
    }
    if err != nil {
        log.Fatal(err)
    }
    process(line)
}
```

WebSocket（回调模式，等价 curl_cffi 的 `ws_connect` + `run_forever`）：

```go
socket, err := session.WSConnectHandlers("wss://example.com/chat", &requests.WSHandlers{
    OnOpen: func(ws *requests.WebSocket) {
        _ = ws.SendText("hello") // on_open 里可以直接发
    },
    OnMessage: func(ws *requests.WebSocket, message *requests.WSMessage) {
        fmt.Println(message.Kind, message.Text())
        if message.IsText() && message.Text() == "bye" {
            _ = ws.CloseNormal()
        }
    },
    OnError: func(ws *requests.WebSocket, err error) { log.Println(err) },
    OnClose: func(ws *requests.WebSocket, code int, reason string) {
        fmt.Println("closed", code, reason)
    },
})
if err != nil {
    log.Fatal(err)
}
defer socket.CloseNormal()
if err := socket.Run(); err != nil { // 阻塞到连接关闭
    log.Fatal(err)
}
```

拉取模式（不使用回调）：

```go
socket, err := session.WSConnect("wss://example.com/echo",
    requests.WithSubprotocols("chat"),
    requests.WithBearer(token),
)
// ...
_ = socket.SendText("hi")
message, err := socket.Recv()
fmt.Println(message.Kind, message.Text())
_ = socket.Close(1000, "done")
```

一个 Session 打开 WebSocket 期间只能专用于该 socket：不要同时用它发 HTTP，
也不要在 `Run` 运行时从别的 goroutine 调 `Recv`。`WSConnect` 接受
`http(s)://` 并自动换成 `ws(s)://`（也可用 `requests.WSURL` 显式转换）。

FTP / FTPS：

```go
resp, err := requests.FTPGet("ftp://user:pass@example.com/pub/file.bin")
// 或显式凭据 / 额外 CA：
resp, err = requests.FTPGet("ftps://example.com/file.bin",
    requests.WithAuth("user", "pass"),
    requests.WithCA(caPEM))
if err != nil { log.Fatal(err) }
fmt.Println(resp.StatusCode) // 226 = 传输完成
os.WriteFile("file.bin", resp.Content, 0o644)
```

`ftp://` 明文、`ftps://` 隐式 TLS、`ftpes://`/`ftps-explicit://` 显式 TLS。
`FTPDownload(url, path)` 直接落盘。

非 HTTP 协议（native `rci_protocol_run`，TLS 指纹同样来自 profile）：

```go
result, err := requests.ProtocolRun("smtps://smtp.example.com:465", map[string]any{
    "from": "a@example.com", "to": []string{"b@example.com"},
    "subject": "hi", "body": "hello",
}, requests.WithImpersonate("chrome150"))
fmt.Println(result.Status, result.Lines)

imap, err := requests.ProtocolRun("imaps://imap.example.com:993",
    map[string]any{"command": "CAPABILITY"})
fmt.Println(imap.Greeting, imap.Lines)
```

原始 TLS 流（自己跑应用层协议，ClientHello 仍是浏览器指纹）：

```go
stream, err := requests.TLSConnect("example.com", 443,
    requests.WithSNI("example.com"),
    requests.WithALPN("h2", "http/1.1"), // WithALPN() 表示不发送 ALPN
)
if err != nil { log.Fatal(err) }
defer stream.Close()
_, _ = stream.Write(request)
body, _ := io.ReadAll(stream)
```

HTTP/3（QUIC）直连，body 通过分块回调返回：

```go
resp, err := requests.HTTP3Do(&requests.HTTP3Request{
    Addr: "cloudflare-quic.com:443",
    Host: "cloudflare-quic.com",
    Path: "/",
    Method: "GET",
    OnChunk: func(chunk []byte) bool { // 返回 false 可中止
        received += len(chunk)
        return true
    },
}, requests.WithImpersonate("chrome150"))
```

`HTTP3Do`（包级）用临时 handle；`session.HTTP3Do(req)` 复用会话的 handle 与
QUIC 指纹设置。HTTP/3 请求没有普通 HTTP 选项（params/cookie/重定向）。

普通请求也可以走 HTTP/3：`WithHTTPVersion("v3")` 从 URL 推导 QUIC 对端，
`WithHTTP3Route` 显式指定 QUIC 地址：

```go
resp, err := session.Get("https://example.com/",
    requests.WithHTTP3Route(requests.HTTP3Route{
        Addr:     "cloudflare-quic.com:443",
        Host:     "example.com", // 覆盖 :authority 与 SNI，可省略
        Fallback: true,          // QUIC 失败时回落到 HTTP/2 或 HTTP/1.1
    }),
)
```

这条路径复用普通请求管线，params/cookie/认证/重定向/重试和响应对象都照常工作
（`FollowRedirects`/`RedirectOn3xx` 控制 QUIC 响应里的跳转）；代价是没有分块
回调，且 native 对 QUIC 连接尝试使用自己的握手截止时间，`WithTimeout` 不会提前
中断它。`WithHTTPVersion("v3")` 与 `WithHTTP3Route` 不能同时使用。

异步请求（native 的 job 线程）：

```go
job, err := session.Start("GET", "https://example.com/slow")
if err != nil { log.Fatal(err) }
defer job.Close()

resp, done, err := job.Poll() // 未完成时 done=false
if !done {
    resp, err = job.Wait(context.Background()) // 或 ctx 超时
}
```

`job.Terminate()` 可取消；job 运行期间该 Session 被它独占（其它调用会等待，
再次 `Start` 立即返回 busy 错误）。

会话元数据：

```go
headers, _ := session.LastHeaders() // 最近一次响应的 header
activity, _ := session.Activity()   // cookie 变更 + 重定向历史
```

指纹细调（curl_cffi 的 `extra_fp`）：

```go
resp, err := session.Get(url,
    requests.WithCiphers("ECDHE-ECDSA-AES128-GCM-SHA256:..."),
    requests.WithCurves("X25519:P-256"),
    requests.WithSigalgs("ecdsa_secp256r1_sha256:..."),
    requests.WithExtensionOrder("0-5-10-13-43"),   // ClientHello 扩展 id
    requests.WithHeaderOrder("host,user-agent,accept"),
    requests.WithHTTP2Settings("1:65536;2:0;4:6291456;6:262144"),
    requests.WithHTTP2PseudoOrder("masp"),          // m/a/s/p 的顺序
    requests.WithGREASE(true),
    requests.WithALPS(true),
)
```

完整列表见 `options_fingerprint.go`：`WithTLSMinVersion`、`WithCertCompression`、
`WithTrustAnchors`、`WithECHConfig`、`WithDelegatedCredentials`、
`WithHTTP2WindowUpdate/InitialWindowSize/Streams/StreamWeight/NoPriority`、
`WithHTTP3Settings/Curves/Sigalgs/ExtensionOrder/PseudoOrder/HeaderOrder`、
`WithQUICCID`、`WithQUICTransportParameters`、`WithInitialPacketNumber`、
`WithKeySharesLimit`、`WithRecordSizeLimit`、`WithPermuteExtensions`、
`WithPreSharedKey`、`WithNewALPSCodepoint`、`WithSessionTicket`、
`WithSignedCertTimestamps`、`WithStatusRequest`、`WithBaseHeaders`、
`WithDefaultHeaders`、`WithStreamBufferChunks`、`WithRetryJitter/Backoff`、
`WithTargetName`、`WithFormBoundary`、`WithSNI`、`WithALPN`，以及
WebSocket 专用的 `WithSubprotocols/WithBearer/WithMaxMessageSize/
WithMaxFrameSize/WithReadBufferSize/WithWriteBufferSize/
WithMaxWriteBufferSize/WithAcceptUnmaskedFrames`，以及握手层指纹
`WithWSHeaderOrder/WithWSDisableTicket/WithWSCertCompression`（会话级）。

`WithSNI`/`WithALPN` 只对 `TLSConnect`、`ProtocolRun` 等非 HTTP 入口有意义；
`http3_*`/`quic_*` 只在 HTTP/3 请求上生效。

## API 对照

| curl_cffi | requests-go |
|---|---|
| `requests.get(url, params=, headers=, cookies=)` | `requests.Get(url, WithQuery/WithParams, WithHeader/WithHeaders, WithCookie)` |
| `requests.post(url, json=)` | `requests.Post(url, WithJSON(v))` |
| `requests.Session()` | `requests.NewSession(...)`，`defer session.Close()` |
| `session.cookies` | `session.Cookies()` / `session.SetCookie` / `DeleteCookie` / `ClearCookies` |
| `session.headers` | `NewSession(WithHeaders(...))` |
| `timeout=` | `WithTimeout` / `WithConnectTimeout` |
| `allow_redirects=False` | `WithAllowRedirects(false)` / `WithRedirects(RedirectNone)` |
| `max_redirects=` | `WithMaxRedirects(n)` |
| `verify=False` | `Insecure()` / `WithVerify(false)` |
| `proxy=` | `WithProxy("http://...")`（会话级或单请求级） |
| `impersonate=` | `WithImpersonate("chrome150")`（会话级或单请求级） |
| `stream=True` | `WithStream(true)` + `resp.IterContent/IterLines` |
| `resp.text` | `resp.Text()` |
| `resp.content` | `resp.Content` / `resp.Bytes()` |
| `resp.json()` | `resp.JSON(&v)` |
| `resp.raise_for_status()` | `resp.RaiseForStatus()` |
| `requests.errors.RequestsError` | `errors.Is(err, requests.ErrTimeout)` 等 |
| `session.ws_connect(url)` | `session.WSConnect(url)` / `WSConnectHandlers` + `Run` |
| `ws.send/recv/close` | `WebSocket.SendText/SendBinary/Ping/Recv/Close` |
| `session.request(...)` 的线程版 | `session.Start(...)` + `Job.Poll/Wait/Terminate` |
| `extra_fp={...}` | `WithCiphers/WithCurves/WithExtensionOrder/...` |
| FTP/FTPS | `requests.FTPGet` / `FTPDownload` |
| 非 HTTP 协议 | `requests.ProtocolRun`（SMTP/IMAP/POP3/LDAP/MQTT/RTSP） |
| 原始 TLS | `requests.TLSConnect` |
| HTTP/3 直连 | `requests.HTTP3Do` / `session.HTTP3Do` |
| `http_version="v3"` / `http3=` | `WithHTTPVersion("v3")` / `WithHTTP3Route(...)` |

`requests.Profiles()` 返回全部 360 个可选名字；`requests.LookupProfile(name)`
返回 `family/platform/http1_only/has_http3` 等元数据；
`requests.SetDefaultProfile(name)` 修改模块级默认 profile。

### 选项作用域

- **请求级**（每次调用都生效，单次请求覆盖会话默认值）：
  `WithQuery/WithParams`、`WithHeader/WithHeaders/WithRemoveHeader`、`WithCookie(s)`、
  `WithBody/WithJSON/WithData/WithFile(s)/WithUpload`、`WithAuth`、
  `WithTimeout/WithConnectTimeout`、`WithProxy/WithProxies/WithProxyAuth`、
  `WithImpersonate/WithJA3/WithAkamai/WithPerk`、`WithVerify`、
  `WithHTTPVersion/WithHTTP1/WithHTTP3Route/WithHTTP3Peer`、`WithStream`、`WithMaxRecvSpeed`、
  `WithInterface/WithDNS/WithDoH`、`WithDefaultEncoding`、`WithDebug`、
  `WithDiscardCookies/WithSplitCookies`、`WithCurlInfo`、`WithExtra`，
  以及绝大多数 `extra_fp` 指纹选项。
- **会话级**（在 `NewSession`/`Clone` 时生效）：`WithRetry/WithRetryDelay`、
  `WithCache`、`WithPoolMaxIdle`、`WithTrustEnv`、`WithCA`、
  `WithClientCertPEM/PKCS12`、`WithBaseURL`、`WithSessionExtra`、
  `WithSNI/WithALPN`、`WithFollowSafe/WithProxyCredentialNoReuse`、
  `WithWSHeaderOrder/WithWSDisableTicket/WithWSCertCompression`，以及 native
  只接受在 handle 上的 `WithTargetName/WithRetryJitter/WithRetryBackoff`。
- **流式请求的额外限制**：native 的流式入口只接受 method/url/headers/body，
  所以请求级 `WithTimeout`、`WithProxy`、指纹覆盖、`WithRemoveHeader` 等在流式模式下不生效；
  请把这类设置放在 `NewSession(...)`，或用 `RequestContext` 的 deadline 取消。

## 错误处理

```go
resp, err := requests.Get(target, requests.WithTimeout(2*time.Second))
switch {
case errors.Is(err, requests.ErrTimeout):
    // 超时
case errors.Is(err, requests.ErrDNS):
    // 域名解析失败
case errors.Is(err, requests.ErrConnection):
    // 连接失败 / 拒绝
case errors.Is(err, requests.ErrSSL):
    // TLS、证书
case errors.Is(err, requests.ErrTooManyRedirects):
    // 重定向次数超限
case errors.Is(err, requests.ErrImpersonate):
    // profile 名字错误，错误信息里带最接近的名字
}

var reqErr *requests.RequestError
if errors.As(err, &reqErr) {
    fmt.Println(reqErr.Kind, reqErr.Code, reqErr.Method, reqErr.URL)
}
```

HTTP 4xx/5xx 默认不是 error（与 curl_cffi 一致），需要时调用
`resp.RaiseForStatus()`。

## CLI

```sh
go run ./cmd/requests-go --version
go run ./cmd/requests-go --profiles | wc -l
go run ./cmd/requests-go --profile-info chrome150
go run ./cmd/requests-go -v https://tls.peet.ws/api/all
go run ./cmd/requests-go -X POST --json '{"a":1}' https://example.com/api
go run ./cmd/requests-go -F note=hello -F file=@/tmp/a.bin https://example.com/upload
```

## 并发模型

一个 `Session` 底层是一个 native handle（一个 tokio current-thread runtime），
调用会被互斥串行化；并发下载请创建多个 Session（或 `session.Clone()`，它会
复制 Cookie jar）：

```go
var wg sync.WaitGroup
for i := 0; i < 8; i++ {
    wg.Add(1)
    go func() {
        defer wg.Done()
        s, err := session.Clone()
        if err != nil { return }
        defer s.Close()
        _, _ = s.Get(url)
    }()
}
wg.Wait()
```

## 验证

```sh
go vet ./...
go test ./tests                       # 本地 httptest：GET/POST/multipart/流式/重试/代理/错误...
go test -race ./tests                 # 通过
```

指纹实测（本仓库 `libs/linux-amd64` 的 release 构建，默认 `chrome150`）：

```
JA4: t13d1516h2_8daaf6152771_d8a2da3f94cd
Akamai h2: 1:65536;2:0;4:6291456;6:262144|15663105|0|m,a,s,p
```

JA4 与技能包记录的 chrome150 抓包一致。Akamai 串中的 WINDOW_UPDATE 与伪头顺序
（`15663105|m,a,s,p`）与技能包里的旧常量（`15597570|m,s,a,p`）不同；用官方
`verify_abi.py --lib libs/linux-amd64 --echo` 对这份 native 库执行也会报同一处
不一致 —— 这是 native profile 数据的版本差异，不是 Go 封装的编码问题（同一请求
的 JA4、TLS 扩展和 ALPN 均正确）。

## 目录

```
*.go                 公开 API（session/options/response/errors/headers/cookies/...）
internal/rci/        cgo 绑定 + 流式 callback + 链接指令
libs/<os>-<arch>/    native 共享库
scripts/             install-native.sh
cmd/requests-go/     curl 风格 CLI
tests/               native smoke + 本地集成测试
```

## 已知限制

- 一个 Session 的 native 调用是串行的（见“并发模型”）。
- 流式模式不支持请求级代理/超时/指纹覆盖（native ABI 限制）。
- multipart 的文件内容在 Go 侧整体编码后发送；超大文件建议用 `WithStream`
  下载，上传暂不支持流式 multipart。
- WebSocket 的 send/close 发生在 native 回调里时依赖 ABI 的“回调可重入”语义；
  一个 handle 同时只有一条 WebSocket。
- `HTTP3Do` 的最终 JSON body 为空，正文只通过分块回调返回（本库已合并到
  `Response.Content`）。
- 普通请求路径上的 HTTP/3（`WithHTTPVersion("v3")`/`WithHTTP3Route`）无法获取
  分块回调，且 native 的 QUIC 连接阶段使用自己的握手截止时间，`WithTimeout`
  不会提前中断它；这种请求也不能与 `WithStream` 组合（会返回
  `ErrInvalidOption`，需要流式请用 `HTTP3Do`）。

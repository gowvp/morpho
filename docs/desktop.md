# AIGC Studio 桌面宿主

## 构建 / 启动

PG506 当前采用 Go 1.27+、Wails 3.2.0、Node.js 22+ 和 Yarn Classic。构建实际原生桌面应用，而不是启动一个公网可访问的 Gin 服务：

    cmd/aigc-desktop/build.sh

产物位于 build/desktop/<平台>-<架构>/，macOS 还生成 AIGC Studio.app，使用本地 ad-hoc 签名、未经过 Apple 公证。--skip-ui 会复用仓库已有的真实 web/dist 构建。--target 支持 darwin/linux/windows 的 amd64/arm64；跨编译能力不等于 Native UI 或目标系统已实测，Windows 需要 WebView2，Linux purego 需要对应 GTK/WebKitGTK 运行环境。

调试可显式指定独立数据目录：

    ./build/desktop/darwin-arm64/'AIGC Studio' --data-dir /path/to/private-test-dir

默认使用系统用户配置目录的 AIGC Studio。宿主调用 bootstrap 启动本地 SQLite、素材库与异步任务循环，退出清理；Unix 数据路径必须仅当前用户可访问。嵌入的 React 资源需要实际 index.html，没有构建则明确失败；不生成假页面。生产入口禁止 server build tag，不会意外打开 HTTP 监听端口。

## 原生桥接

唯一注册的服务 github.com/ixugo/aigc-studio/internal/desktop.Service：

    import { Call } from '@wailsio/runtime'
    const prefix = 'github.com/ixugo/aigc-studio/internal/desktop.Service.'
    const assets = await Call.ByName(prefix + 'ImportFiles')
    await Call.ByName(prefix + 'SaveAsset', assetId)

- ImportFiles() → Asset[]：系统文件选择多选，取消返回空数组。若部分文件无效，已成功的数据仍保存在真实素材库，错误提示已导入数量；前端 finally 重新查询列表。
- SaveAsset(assetId) → void：仅允许真实 UUID，解析既存素材，调用系统保存对话框。取消返回错误“已取消保存”，不要提示保存成功；前端可忽略这个取消提示。没有传入任意绝对路径或源文件的接口。导出拒绝应用内部数据目录、符号链接/目录、变化的文件，核对字节数与 SHA256，再安装完成文件。
- Native 文件对话框未使用脚本冒充系统对话框；浏览器模式使用 File 对象/HTTP 上传和下载，不调用 Native 服务。拖放选用 File 对象和 multipart，不读取 renderer 提供的本机绝对路径。
- Native WebView 内部资源中间件仅路由 /api/v1/... 给真实 Gin handler，其余由 Wails 内嵌资产处理。普通非 v1 API 返回 404。视频/图片可用 /api/v1/assets/{id}/content，完整保留 Range；HTTP 备用下载 ?download=1。CSP 禁止外部页面、脚本与远端媒体，供应商联网只能由 Go 适配器完成；写请求仍需 X-AIGC-Studio: 1 与同源限制。

## 已验证（PG506，本机 ARM64 Go 1.28rc1）

    go test -race -count=1 -v ./internal/desktop ./web

在实际 Core/SQLite/媒体存储、真实 studioapi.New 和 Wails 3.2.0 依赖上通过 8 个主测试及 4 个同源/跨站子测试（依赖更新使用临时 modfile，未擅改共享 go.mod）。

实际合成 PNG 导入、MIME 正确、伪 PNG 被拒、SQLite 重启、导出字节校验、符号链接与应用目录写入拒绝；真实 API 对 wails://wails 和 WebView2 常用 http://wails.localhost 模拟请求格式通过 multipart，Range206 和下载验证，拒绝跨源与无本地授权头的写请求。这里验证的是 HTTP 适配契约，尚不代表原生 WebView 会发出完全相同的头。系统选择器在测试中替换为固定路径 fixture，未在不知情情况下访问用户真实文件。

没有使用真实供应商密钥、私人人脸或收费调用。原生系统对话框交互和目标平台安装运行须实际窗口验收；不能用 Browser/Go 单测冒充。

## Wails IPC 真实浏览器集成回归

使用官方 Wails server tag 的独立测试入口，不改变生产宿主的行为。运行前已安装真实前端依赖、构建 web/dist，macOS 上配置本机 Chromium：

    go build -tags server -o /tmp/aigc-wails-fixture ./cmd/aigc-desktop/smoke
    evidence="$(mktemp -d)"
    /tmp/aigc-wails-fixture -ready "$evidence/ready.json" &
    fixture_pid=$!
    trap 'kill -INT "$fixture_pid" 2>/dev/null || true' EXIT
    while [ ! -s "$evidence/ready.json" ]; do sleep 0.2; done
    AIGC_FIXTURE_READY="$evidence/ready.json" AIGC_EVIDENCE="$evidence" node cmd/aigc-desktop/smoke/browser.mjs

它使用独立临时库、合成 PNG、固定选择器、127.0.0.1 随机端口与每次随机的 fixture secret。并不对外开放原生产品监听。Chrome 也禁止访问外部资源。必要时指定 AIGC_NODE_MODULES、CHROME_PATH。证明真实同源 Wails IPC、导入、下载、Range API 和生命周期绑定限制，而不是原生系统选择框。

本次实际回归和 PG 原生后台启动的限制见 [桌面实测记录](evidence/desktop/README.md)。系统选择器、正常已解锁会话的原生运行，以及 Windows/Linux 实际桌面验收仍需要单独验证。

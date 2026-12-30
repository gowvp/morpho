# 本地验收与复跑

2026-12-30，Apple Silicon（内测名称 AIGC Studio，以下是历史验收记录）。所有素材均为通过 FFmpeg 生成的固定测试图/视频；不调用收费模型、不使用真实凭据或用户私人照片。浏览器实际 Chrome，真实 API、SQLite、真实磁盘写入与读取，Wails 的独立验收见 [桌面报告](evidence/desktop/README.md)。

## 复跑 Web 实际流程

在项目根：

```bash
(cd web && corepack yarn install --frozen-lockfile && corepack yarn build)
./web/tests/run-browser.sh
```

固定脚本在独立 0700 临时目录启动 `-tags e2e` 测试入口，随机 loopback 端口；测试过程禁止外部浏览器请求。不会安装浏览器；默认使用本机 Google Chrome，其他电脑可明确设 `CHROME_PATH`。结束后销毁测试实例和临时素材目录；截图保存至 docs/evidence（覆盖同名测试截图）。

多次真实完整回归通过（包含最终产品代码及前端修正）：
- PNG 实际导入并在素材库选择，图生视频确认素材授权后创建真实本地任务。
- Chrome 解码固定合成 H.264 MP4，480×270、3s，实际播放时间 >0；Range 响应206，用户下载实际179,743字节，SHA256 `76a1fa62ba42e08dd4ecd83ee02ab7da03da594c82f2fc0fb58a76ca47aab6f0` 与本地记录一致。
- 换脸页分别确认两方素材授权，未同意前无法提交；本地演示输出标记为演示，不运行真正换脸/模型。
- 实际配置一个使用合成测试密钥的供应商，仅显示已配置状态；API不返回密钥，没有对该供应商执行任务。
- 拒绝无本地写入头、跨站 Origin、重复 JSON、未授权换脸。
- 页面异常 0，浏览器外部请求 0。
- 1440×900 和 920px 窄窗口实际截图：[工作台](evidence/01-workspace.png)、[素材](evidence/02-library.png)、[生成预览](evidence/03-generated.png)、[任务](evidence/04-jobs.png)、[双授权](evidence/05-reference-face.png)、[供应商](evidence/07-provider-settings.png)。

## Go 合同和恢复

```bash
GOEXPERIMENT= GOTOOLCHAIN=go1.27.3 go test -race -count=1 ./internal/core/studio/... ./internal/provider/... ./internal/desktop ./internal/media ./internal/credential ./internal/web/studioapi ./internal/bootstrap
```

- 实际 SQLite 重启恢复原ID；并发 Step 只提交一次；提交响应未知禁止自动收费重试；下载失败恢复原ID、重新查询原任务以刷新URL；远端状态过期保留原任务并要求明确新收费确认。
- 实际 PNG/MP4 内容校验、文件同长篡改不能上传、错误媒体类型不能标记成功、多个 multipart 文件无部分提交。
- OpenAI 官方 Go SDK 使用真实 TLS httptest（JSON generation、multipart edit、base64 图片结果和503不重试）；兼容视频 gateway 使用实际 multipart/初次POST、Poll、授权 content 下载，并拒绝 OpenAI 已停止的官方 Videos 服务。
- 万相、可灵、Seedance 各自实际 HTTP 合同（路径、参数、鉴权、状态、错误、取消、禁止重定向/重试）通过 synthetic fixture。三者在实际素材已读入后进行官方约束本地校验，先失败后请求时不会进入提交状态。
- FaceFusion optional runner 真实 Darwin 网络隔离探针、超时与进程树终止、输出格式及合成启动器验证；无本地真实引擎，不声称真实推理。
- Wails 官方 server-tag 模式实际 RPC ImportFiles/SaveAsset + 真实文件 SHA 匹配；原生实际 .app 可构建签名、启动数据库且不监听TCP。设备锁屏/无法正常激活使实际原生窗口绘制尚未验收，不将 server 模式冒称原生 UI。详见桌面报告。

## 范围

该版本是本地技术闭环，不代表第三方账户/模型生成质量已经在线验收。实际付费请求、在线任务恢复、真实用户授权换脸、实际 macOS Keychain 持久认证对话及 Windows/Linux 原生窗口/发布仍待用户自愿配置正式账号与设备后验收。macOS ad-hoc 签名，不公证，不公开发布。

## 独立 UI 复验及最终本地包

另一独立 Chrome 浏览器和隔离数据库实际验证真实 PNG+MP4 拖放、参考素材、暂停/恢复同一任务ID、MP4真实播放和保存。发现三项实际 UI 缺陷（暂停漏统计、视频引用图标撑宽、必需素材缺失可点击生成），已修复并对精确前端复测通过，390px 设置重新排列不截断。证据见 [独立验收](evidence/independent/README.md)。

内测版 macOS ARM64 本地包（产品源 `64237ef`，Go 1.27.3、Wails v3.2.0）：
- `build/desktop/darwin-arm64/AIGC Studio.app`，约46MiB，ad-hoc 代码签名 deep/strict 校验成功，Mach-O arm64。
- 可执行 SHA256 `e0d28f773f13e99800bac5e9e48c5a4ce05962897cdf40e810aeee8c1d6067d5`。
- 内嵌 index SHA256 `671f43bea9ef898ed6f463121935826177f51ed75a025d300daf55036e6c893e`、CSS `5c79eff0a49fc350920e717686f4a05a4b3c4a197761818f709ac6806d06af92`、JS `d6479606311aaf2bbe63b67b55b17deceda407692a8e2c0cb93cdefaf7d6e947`。
- 最终源码 Go race 和 vet 通过，最终真实 Chrome 全流程通过。Wails 原生 macOS 窗口尚未实际完成可视化验收（设备锁屏/后台窗口黑色）；不借此宣称旧系统兼容或实际云模型可用。

## Morpho 更名回归

Go 模块、Wails 绑定、前端包、应用名称及本地 API 请求头同步更名。Go vet（默认、e2e 和 server 标签相关入口）及前端 TypeScript/Vite 构建通过；Wails server-tag 实际 Chrome IPC 回归通过，合成 PNG 导入/导出 SHA256 一致、Range 206、未授权请求 403、0 页面错误、0 外部网络请求。见 [当前界面](evidence/morpho-workspace.png) 和 [回归数据](evidence/morpho-ipc-result.json)。不是原生系统窗口、真实云生成或换脸推理验收。

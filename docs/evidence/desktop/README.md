# AIGC Studio 桌面实测（2026-12-30）

## 验证边界

- 主线 UI 冻结 `e5e858f`，原生宿主合并构建源码 `cd2fe6c0618389a8b4ffbe1928ecf7fdf37664fe`。真实 React + Ant Design + Vite 8.4.6 产物。
- 真实 PG506 macOS 27.0.1 / ARM64，Go 1.28rc1。构建产物 ad-hoc 签名，`codesign --verify --deep --strict` 通过。链接器对依赖的 macOS 版本发出警告；不能声称已兼容 macOS 11/13。
- 原生应用早一版（UI `296b877`，宿主相同）在 PG 后台启动，系统窗口已创建、隔离 SQLite 成功初始化、进程没有 TCP listener，但捕获到原生 WebView 为黑色（pg-native-blank.png）。未把它当作原生验收通过。最终冻结版本重新打包、签名检查通过。另一设备 xx Mac 处于锁屏状态，不解锁或唤醒，不声称该设备界面已验收。
- Wails **官方 server build tag** 用完整冻结版 UI、真实 Wails Go RPC 绑定、真实 GoDDD/Gin API、实际 SQLite 和固定的合成素材选择器；这些证据不是原生窗口或系统文件对话框交互。生产入口仍以 `!server` 隔离，未开放端口。
- 两次 Wails browser IPC fixture 执行均通过。最终结果见 `wails-ipc-result.json`：原生形式调用 ImportFiles/SaveAsset（实际 Wails `Call.ByName`），合成 PNG 导出 7,763 字节，SHA-256 与源图一致；不存在的素材路径拒绝，生命周期方法不绑定，API Range 206，静态和 IPC 端点未带 fixture secret 均 403，0 个页面异常和 0 个外部请求。System.IsDesktop() 在 server mode 为 false。截图 wails-page.png、wails-library.png 是真实 headless Chrome，不是 native WebView。
- 没有读取私人素材、调用供应商模型、使用真实 API Key、支付或启动真实换脸程序。

## 本地包指纹

- 最终冻结 UI 的 index.html SHA256 `4ab71abb81654d5f1095e6c968dfebeedd1f371871f01362501d90765c64e02e`。
- JS SHA256 `5a716dfe628a5597509e4000af2ac449aa9e537222ef565df9c222b4d478cac8`；CSS SHA256 `7f45399fb19d8a50b2a915b2177c667d67db9d01b5506b6f600a23bdd762a299`。
- 最终原生 ARM64 可执行文件 SHA256 `156750edab93b495e97e2ab9348d0f98485c9ee1e08d413ef0a47d51d50a2d8a`，macOS 包约 42 MiB；保留代码签名的 ZIP（含纯合成 PNG、MP4）14,998,881 bytes，SHA256 `1e8bfda0cb80e088f6550c9f804010333caca600ef1a5722d6085dfb1f1e82ed`。
- 未生成正式发行版或公证签名，Windows/Linux 的原生安装、WebView、系统文件选择器待真实目标环境验收。

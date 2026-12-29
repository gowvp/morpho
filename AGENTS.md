# AIGC Studio

- 使用实际 GoDDD v1.8.3 项目架构、Go 1.27、SQLite（本地工作台）、Wails 3、React、Vite 8、Ant Design、TanStack React Query、Yarn；web 文件内嵌二进制，默认原生桌面，不监听公网。
- Core 依赖领域 Storer/Port，DB/供应商/文件/凭据为被动适配器，HTTP/Wails 为主动适配层；不要手写 wire_gen.go；按 goddd、use-modern-go、tdd-mastery、git-workflow、persistent-memory skills。
- 用户密钥不入 SQLite、URL、导出、终端日志或 WebView localStorage；系统安全存储可用时由用户明确选择保存，否则仅会话内存。真实供应商操作必须由用户提供密钥及确认计费/素材授权；合成测试只用本地 mock/httptest，禁止自动上传现实人物私人素材。
- 不绕过模型安全/身份限制；换脸须双方图片授权，不提供冒充或违法用途；生成物标识 AI。模拟模式清晰显示不是实际模型推理；未知能力不虚构。
- 任务外部ID持久化；网络不明或崩溃后的 submitting 状态禁止自动重复收费请求；下载失败只重试下载。重启仅恢复已经记录ID的任务或尚未发出的明确 queued 请求。
- SQLite及媒体存系统用户数据目录，真实MIME和大小限额，安全根目录路径；避免任意文件读写和未经授权远程URL。只测试授权合成素材和临时环境。
- 页面清晰、无冗余描述/emoji。对照官方接口而非猜测；测试真实入口、状态恢复和错误，不把 mock 说成实际到账/真实模型可用。每步本地提交、留Git bundle；不推送/发布。

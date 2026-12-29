# 万相 3.0 HTTP adapter

按现行官方文档接入业务空间地域 URL，例如 https://<WorkspaceId>.cn-beijing.maas.aliyuncs.com。必须由用户提供实际 endpoint 和 API Key（同地域），没有通用旧版 endpoint 默认值。

- POST /api/v1/services/aigc/video-generation/video-synthesis，Bearer 及 X-DashScope-Async: enable，model、input.prompt/media、parameters。
- GET /api/v1/tasks/{task_id}，返回 output.task_id/task_status/video_url。映射 PENDING/RUNNING/SUCCEEDED/FAILED/CANCELED/UNKNOWN；UNKNOWN 是过期或不存在的待核对状态，不自动重新提交。任务和结果URL官方有效期24小时，建议15秒轮询；本 adapter 不主动轮询或下载。
- 模型 wan3.0-video 或 wan3.0-video-prime。保留可配置分辨率 480P/720P/1080P、比例、智能时长、显式音频 true/false。
- 文生、仅首帧/首尾帧、全能参考（参考图片、视频、音频）分别验证互斥与限制。只把用户明确授权的 JPEG 或不透明PNG 原始字节编码为 data URL；其他图格式未接入本地字节。地址素材只接受 HTTPS 或官方临时 oss://dashscope-instant/ 路径（供应商还支持HTTP，出于安全本接入不默认允许）；不自动公开本地文件。
- 如果已知参考媒体时长，预先检查总输入/输出时长；远程素材内容、尺寸、未知时长由供应商验证。不实现自动临时上传、文档或外链扫描。
- 非成功/网络错误不传递原始供应商消息，防止密钥或提示词落日志。拒绝重定向，不自动重试生成 POST。
- 真实 httptest 覆盖正式请求路径、headers、内容、分辨率/音频、状态、无效请求、错误和结果；未访问付费 API，不代表账户权限已验证。

官方 API: https://help.aliyun.com/zh/model-studio/wan3-video-generation-api-reference

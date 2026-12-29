# Kling 4.0 adapter

独立 Go HTTP 客户端，密钥仅来自当前请求，不持久化、不回显供应商错误原文，不自动重发付费生成 POST，不自动跟随 HTTP 重定向或上传本地文件。

- TextToVideo: POST /text-to-video/kling-4.0
- ImageToVideo: POST /image-to-video/kling-4.0（V1 仅首帧）
- OmniVideo: POST /omni-video/kling-4.0（参考图、参考视频或首/中/尾帧）
- GET /tasks?task_ids=...：返回任务数组，匹配指定任务 ID；仅有 HTTPS video output 才视为成功。submitted/processing/succeeded/failed 映射到本地状态。
- 参考图可用授权 HTTPS URL 或 JPEG/PNG 原始字节（编码为官方 raw base64 字符串）；本 adapter 对上传图额外设置总输入 60 MB 上限。参考视频只传用户明确授权的 HTTPS URL，绝不自动公开本地文件。URL 媒体尺寸/内容最终由服务端验证。
- 保守 V1 能力：720p/1080p，3–30s；不实现尚未验证的4K、中间资产上传、语音参考、删任务。设置留空让供应商采用默认值；原声音频仅在 Omni 视频参考有意义。
- Base URL 默认为 https://api-singapore.klingai.com；自定义 HTTPS 后端须由用户配置，明文只准本机 fixture。HTTP 客户端超时最多90秒。创建失败/超时可能已被供应商接受，请保留 external_task_id 到供应商后台核对，不能盲目重发。
- 所有测试均本机 httptest，未请求在线生成、未计费、未验证账号权限或在线模型质量。

官方依据：
- https://kling.ai/document-api/guides/get-started/quick-start
- https://kling.ai/document-api/updates/api
- https://kling.ai/document-api/api/video/4-0
- https://kling.ai/document-api/api/video/4-0/text-to-video/query-text-to-video-single
- https://kling.ai/document-api/api/usage-guide/kling-4-0-prompt-guide

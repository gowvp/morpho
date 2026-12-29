# 火山方舟 Seedance adapter

- 官方 POST /api/v3/contents/generations/tasks 和 GET /api/v3/contents/generations/tasks/{id}，Bearer API Key；创建通常仅返回任务 ID，轮询才有 status/content.video_url。状态覆盖 queued/running/succeeded/failed/cancelled/expired；成功须有有效HTTPS视频地址。视频URL有效期24小时，任务ID通常7天，适配器不自动轮询或下载。
- 创建要求用户填写实际已开通 Model 或 Endpoint ID。Profile 可明确指定 2.6、2.6-flash、2.5、2.5-flash、2.0、2.0-fast、2.0-mini；能识别标准模型名时自动采用对应已核实能力。Opaque Endpoint ID 不猜测新版本能力，默认保守 720p、4–15 秒、参考图片9/视频3/音频3，非用户明确配置不发送新版本特有字段。
- 2.5/2.6 图生首帧/首尾帧比例只允许 adaptive 或默认；全模态参考模式明确发送 omni_reference_task_type=reference（不实现编辑/延长）；2.0 系列不发送该新字段。能力校验按实际官方版本的时长、分辨率和参考数量。
- 本地 JPEG/PNG 原始字节转官方 data URL，图片总原始字节≤45 MB，完整JSON≤64 MB。参考视频音频保守仅接受显式 HTTPS 或供应商已授权 asset://ID，绝不自动公开用户文件或规避平台真人参考认证限制。
- 拒绝重定向，不自动重发付费 POST，禁止外部错误消息回显到日志。真实账户、区域开通、实际输出模型质量及HEVC播放兼容性待验证。以下只通过本地 httptest，不访问收费API。

官方契约：https://docs.volcengine.com/docs/ark/create-video-generation-task-api?lang=zh 和 https://docs.volcengine.com/docs/ark/get-video-generation-task-api?lang=zh

# AIGC Studio：开源参考及 V1 设计

用户目标：独立桌面 AIGC 工作台。上传素材、授权换脸、提示词生成视频、以图片或已有影片为参考，接入 OpenAI 兼容、阿里万相、Seedance、可灵供应商，生成结果必须能在本机预览和下载。使用 GoDDD + Wails 3。今天北京时间 08:00 停止研发，无论完成度；没有真实凭证与授权，不发起付费生成或上传真实私人照片。

## 参考项目（借鉴产品组织，不复制源码）
- [Vinci](https://github.com/tryvinci/vinci)：MIT；工作台、素材库、镜头与时间线、效果模板、按供应商适配、演示模式与真实计费区分。V1 仅取任务和素材闭环，暂不做复杂节点/时间线。
- [Open Higgsfield](https://github.com/shobankr/open-higgsfield)：MIT；模型能力决定表单（文生/图生/参考/编辑/换脸），生成历史，使用自己的 key。只借鉴能力驱动表单，保留安全使用约束。
- [Higgsfree](https://github.com/l-portet/higgsfree)：本地生成历史和素材，简洁的 BYOK 工作台。不要把 key 储存在 WebView localStorage。
- [FaceFusion](https://github.com/facefusion/facefusion)：提供 headless-run 及源/目标/结果的替换工作流；[上游真实 CLI 测试](https://github.com/facefusion/facefusion/blob/master/tests/test_cli_face_swapper.py)。不是允许任意分发模型的许可证，V1 可使用用户自行安装的可选本地引擎或真实图像编辑 API；不要下载未确认商用模型、不打包第三方模型、不声称模拟等于实际换脸。必须双方素材使用权确认，生成物明确标识。
- 用户说的“libav 还是啥”尚未明确，LibAV 是媒体处理工具而不是此类 AIGC 工作台，不擅自认定品牌。FFmpeg 可做本地媒体检查/演示视频，非生成模型。

## 当前官方接口及限制
| 接入 | 真实接口/依据 | V1 边界 |
|---|---|---|
| OpenAI SDK 兼容 | [Images edits](https://developers.openai.com/api/reference/resources/images/methods/edit) 可接多张源图及文本，图片生成走 Images API；[Go SDK](https://github.com/openai/openai-go) | 真实 OpenAI Videos API 已于 2026-09-24 [停止](https://developers.openai.com/api/docs/deprecations)。不要伪装 OpenAI 自有视频可用；仅可选、用户明确配置兼容网关的 /videos 合同，按网关协议验证。图像生成/编辑本身正常；换脸类使用明确授权参考图，提示式编辑非像素确定性。|
| 阿里万相 | [万相3.0 API](https://help.aliyun.com/zh/model-studio/wan3-video-generation-api-reference)：POST /api/v1/services/aigc/video-generation/video-synthesis，Bearer + 异步 header，input.prompt/media、parameters，GET /api/v1/tasks/{id}，output.task_status/video_url。采用可配置 Workspace+地域 base URL。 | 文生、首帧、参考图（data URL）明确支持，参考视频/音频要正式公网 URL 或官方临时上传 URL，不自动公开本地文件。首尾帧与 reference 模式不能混用。不在任务失败后自动重新收费提交。|
| Seedance (火山方舟) | [创建](https://docs.volcengine.com/docs/ark/create-video-generation-task-api?lang=zh) POST /api/v3/contents/generations/tasks；[查询](https://docs.volcengine.com/docs/ark/get-video-generation-task-api?lang=zh) GET /api/v3/contents/generations/tasks/{id}，Bearer、content[]、type=text/image_url/video_url+role，成功 content.video_url。 | 模型/Endpoint ID 可配置，文/图/多模态分别校验，供应商真人参考素材有明确限制，不绕过。直接本地图片可编码 data URL；视频/音频素材根据官方协议传递，不能直接发本地路径。|
| 可灵 | [官方快速开始](https://kling.ai/document-api/guides/get-started/quick-start) 现行 Bearer API key；[4.0 Omni](https://kling.ai/document-api/api/video/4-0)、[4.0 发布更新](https://kling.ai/document-api/updates/api) 公开新的 /text-to-video/kling-4.0、/image-to-video/kling-4.0、/omni-video/kling-4.0，而非臆造为旧版 /v1/videos。 | 确定当前版本请求结构与查询/输出路径后增加能力，不静默兼容猜测。官方 API 网页若无法获取字段，标识未验证，保留可配置 adapter 和合同测试。|
| 阿里图像脸融合（可选） | [官方旧版图像人脸融合](https://help.aliyun.com/zh/viapi/developer-reference/api-image-and-face-fusion) 需要模板、访问授权及独立企业白名单；不同于万相。 [万相视频换人](https://help.aliyun.com/zh/model-studio/wan-animate-mix-api) 是人物替换，不等同普通静图人脸融合。 | V1 不承诺未经真实验证的已停维护接口；优先可选引擎及图像编辑素材流程。|

## 闭环与验收
1. 素材库：拖入图片/视频，读取真实 MIME 并限制大小，按 ID 和安全文件名保存，引用现有生成物；禁止任意文件路径读取或隐式分发。
2. 创作面板：文生视频、图生/首帧、参考生视频、图像编辑/授权换脸，基于配置模型能力显示时长、比例、分辨率和角色素材。逻辑与 UI 一致，不支持项明确置灰。
3. 任务库：SQLite 保存请求快照、状态及外部 ID；queued → submitting → running → downloading → succeeded/failed/cancelled。异步轮询可恢复，避免重复收费，提交超时不假设失败后自动重发；重试显式、新任务可追溯；保存结果文件验证内容。密钥不出现在日志、URL、导出与前端 localStorage。
4. 配置：本地 Wails bridge/Go 后端密钥安全存储、provider capability 和可测试 base URL；GoDDD Core 依赖 port/store，外部 adapter 实现；原生系统文件对话框和媒体预览，React/Vite8/Ant Design/React Query。按系统数据目录隔离素材与凭证。
5. 无付费和公网依赖地端到端运行：示例模式必须清晰显示“演示，不是 AI 实际推理”，local fixture 返回素材检测与输出视频；至少逐供应商 httptest 校验实际 JSON/HTTP 路径/头、超时、空结果、错误、重启。真实账户生成列为尚未验证，严禁把本地 fixture 成功说成线上 API 或模型质量已验证。

## 最接近目标的桌面参考

[Flaq Open Media Creator](https://github.com/flaqai/open-ai-creator-desktop)（MIT，Tauri 2 + React）比完整电影剪辑工作站更贴近本次 V1：同一创作区切换模型和模式，有独立素材库、可恢复的任务、真实原生保存和日期归档。其历史任务恢复只查询原任务，落盘出错只重试下载；对用户付费和临时 URL 很有价值。建议重点借鉴这种产品结构，而不是首先做无限画布。

[Open Video Studio AI](https://github.com/acid1030/open-video-studio-ai) 是本地资产驱动的多阶段视频生产工具；其角色、场景、关键帧和分镜组织可作后续扩展。V1 不把剧本、配音、剪辑与发布混进最小的 AI 生成工作台。

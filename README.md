# Morpho（幻蝶）

本地 AI 图像与视频创作工作台。GoDDD + SQLite + Wails 3，React / Vite 8 / Ant Design / TanStack Query。素材、任务和成品均保存在本机。应用不启动公网 HTTP 服务。

![创作工作台](docs/evidence/morpho-workspace.png)

## 启动

需要 Go 1.27.3+、Node 22.23+、Yarn 1.22 和 Wails 3 运行环境。

```bash
make desktop
# macOS: build/desktop 下的 Morpho.app
```

已有本地构建时也可在项目根运行 `go run ./cmd/morpho-desktop`。不使用旧 GoDDD 模板的 Web server 入口，不运行 Dockerfile / docker-compose.yml（它们属于初始化模板，非本项目发行方式）。可使用 `-data-dir` 指定专用本地数据目录。新版默认数据目录为 `Morpho`；旧内测版的 `AIGC Studio` 数据不会被修改，可通过 `-data-dir` 指向旧目录继续使用。由于新应用使用新的系统钥匙串服务标识，旧供应商密钥如有保存需重新配置。

## 操作

1. 在素材库拖放或导入图片/视频/音频。
2. 工作台选择文生视频、图生视频、参考视频、文生图、图像编辑或授权人脸参照编辑。
3. 本机固定测试素材的 **本地演示** 默认可用，明确标识演示，不会调用模型；新增实际供应商配置需自行输入服务地址（部分供应商有官方默认地址）、模型和 API 密钥。
4. 确认素材授权、可能收费，在任务列表跟踪真实供应商任务。下载失败恢复原任务，不重复生成。提交结果不明时，明确确认后才允许新任务。
5. 预览真实落盘内容，导出时使用原生系统保存窗口。

## 供应商

| 类型 | 实际接入 | 说明 |
|---|---|---|
| OpenAI / 兼容图像 | 官方 Go v4 Images SDK，Generations / Edits | 文生图、图片编辑、授权人脸参照编辑；不是确定性几何换脸。 |
| 自有兼容视频网关 | 旧形态 `POST /videos`、GET状态、GET content | 只接明确自有兼容 HTTPS 网关。OpenAI 官方 Videos 已停运，不使用其官方地址。V1 720p、4/8/12秒。 |
| 阿里云万相 | Wan 3.0；工作空间地域地址 | 需自有 Workspace ID、API Key，文/图/参考生成。 |
| 火山方舟 | Seedance 2.x 官方任务协议 | 模型/Endpoint ID；V1保守720p、4–15秒，图生自适应首帧。 |
| 可灵 | 4.0 专用接口、任务查询 | 文/图/Omni 参考生成，720p/1080p。 |
| FaceFusion 可选本地 | 官方 `headless-run --processors face_swapper` | 仅用户已经安装 CLI 和本地模型、满足授权与沙箱能力时启用。默认不启用，不自动安装/下载引擎或模型。 |

本地上传支持 JPEG/PNG 等受支持格式；远程参考视频和音频必须由用户提供授权 HTTPS URL，不把本地文件悄悄上传到开放文件服务器。保守模型能力限制详见各 adapter README。模型/账号/区域实际权限由供应商决定。当前真实云 POST **未实际收费调用**，接口仅通过本地真实 httptest 合同验证。

### 可选本地换脸

在已合法安装 FaceFusion、准备本地模型并且启用网络隔离能力的设备，从终端运行：

```bash
MORPHO_ENABLE_FACEFUSION=1 go run ./cmd/morpho-desktop
```

探针通过才出现 FaceFusion 本地供应商，创建时名称和 model `facefusion-local` 即可，不需要密钥。此前验收环境未安装实际 FaceFusion，只有离线启动器与输出校验的安全合成测试；真正推理尚未验收。Windows 暂不启用此 runner，Linux 沙箱未实机验证。参照编辑与 FaceFusion 实际换脸不同。

## 本地安全

- 系统钥匙串（macOS）可选保存 API Key，其他平台/不保存时仅会话内存。SQLite 不保存密钥。
- 明确素材上传和费用授权；人脸两方均授权。AI 生成结果在创作及素材库中标注。
- 远端请求不自动重试收费 POST、不自动跟随重定向，实际 DNS/连接禁止回环及内网地址。仅本地测试注入特定 transport；真服务不开放测试地址。
- 任务外部 ID、模型/地址快照和下载状态写入 SQLite；系统关闭时失去提交响应标为 unknown，不会重发。
- 保存/导入使用受控文件路径，数据目录加实例锁。只允许同源 API，阻止跨站写入。

## 验收

```bash
GOEXPERIMENT= GOTOOLCHAIN=go1.27.3 go test -race -count=1 ./internal/core/studio/... ./internal/provider/... ./internal/desktop ./internal/media ./internal/credential ./internal/web/studioapi ./internal/bootstrap
cd web && corepack yarn build
```

浏览器整流程回归使用内置合成素材和仅绑定 127.0.0.1 的 `-tags e2e` 测试服务，不调用真实供应商；命令见 [测试说明](docs/acceptance.md)。[调研和官方合同](docs/research.md)；[原生桥](docs/desktop.md)。

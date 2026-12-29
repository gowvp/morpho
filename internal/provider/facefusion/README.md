# 可选本地 FaceFusion

真实专用换脸的独立入口，与 OpenAI 兼容多参考图提示式编辑不同。必须由用户事先安装并授权使用 FaceFusion 及模型，并确认源人脸和目标图片的合法使用权。此仓库不包含、下载或发布任何 FaceFusion 代码、权重或额外软件。当前仅接受授权本地 JPEG/PNG 两张图片并生成 PNG；视频换脸、在线模型和任意自定义命令未实现。专用引擎不读取提示词，不声称等同提示式生成。

调用者仅应在用户显式启用后调用 New(ctx) 并注册 catalog。New 只认当前 PATH 下的 facefusion 命令，解析固定绝对路径，启动离线沙箱内的 headless-run --help，必须实际包含当前官方参数。无已安装引擎、沙箱或参数支持即不启用。用户安装的 launcher 应能从独立工作目录定位自己已安装的代码及模型。

官方真实入口：
- https://github.com/facefusion/facefusion/blob/master/tests/test_cli_face_swapper.py
- https://github.com/facefusion/facefusion/blob/master/facefusion/program.py

官方现行 CLI 的 headless-run 可能下载缺失模型，未找到适用于该版本、可独立验证的禁止下载参数。因此执行前强制 OS 网络隔离：macOS 系统 sandbox-exec deny network*；Linux 仅使用系统已安装 bubblewrap --unshare-net（尚未经 Linux 原生实测）；Windows/无沙箱明确不可用，不退化为普通执行。此举防止引擎联网获取模型或传输源素材，不规避 FaceFusion 的内容/许可检查。用户安装引擎属于受信代码，本方案不是用于运行不可信任意二进制的完整文件系统隔离。

采用 0700 单任务独立目录、0600 素材、独立 jobs/temp、固定参数列表、无 Shell 拼接、不传 HTTP Key / 原进程秘密环境、不保留引擎 stdout/stderr。失败或取消不保存输出，取消杀整个子进程组；生成必须实际存在且为可完整解码的 PNG，返回 Go bytes 经 Core 按正常生成素材保存。没有远程任务ID、远程下载、轮询或重复提交。Core 负责用户授权 source/target，并标识生成内容。

真实 PG506 测试（Go 1.27.3）：
- 已安装固定名称 synthetic launcher 经过真实 CLI 参数探针、私有临时图片、真实独立进程，返回一张明确是 fixture 的 PNG；此 fixture 不进行换脸推理。
- 无 facefusion 命令不启用；拒绝远程人脸素材、坏 PNG 结果；子进程组取消后无法继续创建完成标志；不继承测试私密环境变量。
- 真实本机 HTTP 服务器一开始可连通，sandbox-exec 子进程实际访问被阻断，服务端请求计数保持0。
- 本机没有真正 FaceFusion，未执行任何真实模型推理、未下载模型、未用私人素材。Linux/Windows 未声称原生可用。go test -race ./internal/provider/facefusion -count=1 与 go vet 通过。

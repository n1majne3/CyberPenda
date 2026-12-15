# CyberPenda 运行时控制对照记录

实验时间为新加坡时间 2026 年 12 月 14 日至 15 日。CyberPenda 基线为 `22b60008ae4d4757bb868151cae39020d4d29f30`。实现决策见 [ADR 0048](../adr/0048-live-turn-queue.md)。

## 固定版本和证据

参考项目通过临时浅克隆取得。版本号取自对应包的 `package.json`。用 `reference-probes.mjs` 在 Node.js 22.23.4 上直接执行指定提交的 TypeScript 模块，替换框架依赖。结果的有效范围是下列函数和输入。三个桌面产品的全流程行为和性能仍待验证。

| 项目 | 提交和版本 | 执行的源文件与观察 |
| --- | --- | --- |
| T3 Code | `9516158934e2e361f0085c92dcec73c04d8473a5`，server 0.1.16 | `apps/server/src/orchestration-v2/QueuedRunOrder.ts` 对 A、B、C 排序。把 B 标为运行中后，待发送项为 A、C。`Adapters/CodexSteerReceipts.ts` 收到匹配客户端 ID 的记录后只确认一次。`apps/server/stories/SteeringAndStop.story.ts` 另有 Stop 保留队列的测试定义。 |
| Orca | `stablyai/orca`，`cdbfe1cf167c1aef1f01889a683d032c6daa0bcb`，1.4.214 | `src/main/native-chat/agent-session-wire/delivery/structured-agent-session-queued-gate.ts` 在存在待答问题且当前轮繁忙时返回 `prompt`。移除问题后返回 `working`，空闲后解除等待。`queued-message-table.ts` 将 `waiting` 和 `returned` 识别为未结算项。本机 Orca CLI 报告 1.4.310，源码实验绑定左列提交。 |
| Paseo | `91ca4a4072565f27f5e9d890f6f8ed25ecf3684c`，server 0.21.3 | `packages/server/src/server/agent/agent-messages/internal/queue-state.ts` 中，对三条暂停的消息提升 B 会释放 A、B。开始调度 A 后，撤回 A 返回 `already_dispatching`，撤回 C 成功。 |
| CyberPenda | 本工作区，Windows 和 Ubuntu WSL，Go 1.27.2 | 在真实 daemon、SQLite、构建后的网页、无头 Chromium 与可控 Provider 上执行。桌面 Task 宽 1180 像素，移动 Session 宽 390 像素。独立协议实验连接本机 Codex CLI 0.177.4，模型由回环 HTTP 服务模拟。 |

## 运行记录与选择依据

同一个请求在旧的 Task 入口返回 `200` 和 `steering_requested`，在 Session 入口返回 `202`，后者的 `accepted_steering` 查询为空。新入口在两类所有者下都返回 `202` 和可查回执。同一请求 ID 的相同输入重放返回已有结果，更换文字、排队意图或附件内容返回 `409`。一次本地样本中 Task 的前三次入队为 2、2、2 毫秒，Session 为 6、7、4 毫秒。计时覆盖 HTTP 受理，排队等待时间另计。

选择逐条交付，每次只提前发送用户选中的一条。试验中 Paseo 的前缀策略会同时释放另一条指令。CyberPenda 工作区对每条消息显示独立操作，选择 B 后保留 A、C 的顺序。复用持久化回执还允许页面刷新后恢复列表，在发送前撤回，并把未知交付结果交给操作者核查。

| 场景 | 实测结果及限制 |
| --- | --- |
| 生成时连续改向两次 | Codex 的 `turn/steer` 在 2 毫秒和 1 毫秒内分别确认相同 Turn。错误目标返回 `-32600`。中断确认耗时 5 毫秒，随后收到 `turn/completed` 的 `interrupted` 状态。此时匹配两个客户端标识的 `item` 事件数为零。对已完成轮再次改向也返回 `-32600`。界面只承诺 Steer 已被接受。 |
| 忙时排队三条 | 初始工作轮保留。每次发出匹配的完成事件后，模拟 Provider 收到一条新工作消息。三条消息按原次序交付，重复提交不增加调用。真实工具执行期间的时序尚待实测。 |
| 提前发送第二条 | Chromium 刷新后选择 B。Task 执行同轮改向，Session 执行显式中断替换。取消 A 后只剩 C。编辑中的草稿保留。选中 Steer 时，方法缺失的故障注入只产生一次 `turn/steer` 请求。 |
| Stop 与 Resume | 浏览器停止后待发送项清空。重复原请求返回已有记录。Go 另测已完成 Task 的发信恢复、原生会话回退和 Sandbox 退出顺序。另用真实 Podman 容器验证停止、重建和续接原线程。 |
| 原轮与改向竞态 | 旧代码会把过期替换请求交给传输层并等待旧轮结束。新增检查在持锁读取当前轮次后拒绝过期请求，传输调用数为零。 |
| 发送中断线 | 注入 EOF、意外 EOF、管道关闭和会话关闭。原先显示拒绝或关闭，现在显示交付未知。模型仍在执行的情况需要人工核查。 |
| daemon 重启 | 在实际 SQLite 文件写入发送边界前后两条记录，连续重开两次。失去原会话的未发送项明确失败，已开始发送的项保持 `action_required`。 |
| 存活但无进展 | 运行现有 Task、Session 的无进展检测、恢复次数、进展恢复后撤销和默认关闭测试。测试注入时间和事件。 |
| 模型和 Provider 变化 | 旧实现出现过 Task 提前显示新模型和 Session 交付后仍显示旧模型。新路径在交付前保留原选择，到达 Provider 后匹配新模型。另运行 Codex、Claude Code、Pi 的切换及恢复测试。 |
| 刷新、切换与网络失败 | 真实页面刷新后重建队列。Vitest 验证旧页面的迟到回执、Stop 与发送并发、网络丢失确认后在同一页面重试沿用原 ID。 |

## 容器实测

2026 年 12 月 15 日 02:12（新加坡时间）复核 `ghcr.io/n1majne3/cyberpenda-sandbox:latest`。Windows 上运行原生 daemon 测试进程，Podman 5.8.2 通过 WSL2 运行 Linux amd64 容器。虚拟机的代理连接失败后，Windows 通过 GHCR 下载 OCI 清单及镜像层，逐层验证 SHA-256 并导入同一 Podman 存储。

| 标识 | 实测值 |
| --- | --- |
| 多架构清单 | `sha256:ad215c51c5a8fd3bc812f0680a5df87a79e92716a92634aeb4bcca9faf40299e` |
| Linux amd64 清单 | `sha256:0329415da11b58a4107c17d4785553708c4e7f1b9a10e509c0b62b6cf5591568` |
| 镜像源码版本 | `ba59c83358b881149f53232aefb156ad35b84d12` |
| 镜像内的 Codex | `codex-cli 0.177.3` |
| 镜像自带的 Provider Bridge | `sha256:003f5d2d25f9958106c999f48521d36180eba8bb5d04ea15afad38dcb00beead` |
| 工作区构建的 Linux Bridge | `sha256:c583c95b0d4797aed01707b4f4047fa96bbba3f1a0ad99864c6e21432db37f75` |

`TestSandboxProviderLifecycleLive` 使用 daemon 生成的启动配置，逐一检查 Codex、Claude Code、Pi、DSH 的握手、原生会话标识、切换 Continuation 时的复用和关闭。关闭后查询包含已停止实例的容器列表，按原容器 ID 核实删除结果。

`TestSandboxRuntimeTurnQueueLive` 通过 Task 和 Session 的 HTTP 入口驱动 Codex。容器使用 `--network=none`，`sandbox_probe.py` 在容器回环地址模拟 Responses 流。测试替换容器预检探针，保留正式的启动参数投影、目录挂载、协议桥、Codex 进程与 SQLite。该实验验证控制协议、请求内容和执行顺序。下节记录真实模型链路。

- 忙时排队三条，重复提交同一请求。拒绝过期轮次后提前发送第二条，再次改向仍沿用原轮次。一次改向可触发额外的模型请求，因此以轮次标识、消息内容和模型名称核对换轮。撤回第一条后按新模型中断并替换，原生线程与容器 ID 保持一致。分两次释放响应流，核对其余消息按顺序抵达模型端。
- Stop 取消等待中的消息，回执为 `owner_stopped`。真实容器曾使 Session 在释放连接时抢先写入 `session_closed`。修复后，Stop 会取消等待并持有控制权，Resume 使用新容器和原 Codex 线程。
- 在恢复的线程里，测试端收到 Codex 的改向确认后记录轮次并立即退出，阻断确认返回 daemon。已发送项为 `action_required / delivery_ambiguous`，等待项明确失败，两个容器都已回收。
- `TestSandboxRuntimeTurnQueueBrowserLive` 使用 Chromium 验证宽屏 Task 和窄屏 Session 的排队、刷新、同轮改向确认、撤回、草稿保留和停止。另有四组可控 Provider 的 Host 与 Sandbox 浏览器用例覆盖中断替换。

## Magpie 与 LiteLLM 真实推理

2026 年 12 月 15 日 02:35（新加坡时间）再次读取 GHCR，Linux amd64 摘要与上表一致。本次使用 Magpie 清单中 LiteLLM 提供的 DeepSeek V4 Flash 0731 路由，按模型响应确认实际服务。

| 容器进程 | 实际模型协议 | 忙时操作 | 官方镜像 API | 官方镜像 Chromium |
| --- | --- | --- | --- | --- |
| Codex | Responses | 同轮改向，再强制中断替换 | Task、Session 通过 | Task、Session 通过 |
| Claude Code | Messages | 中断替换 | Task、Session 通过 | Task、Session 通过 |
| Pi | Chat Completions | 中断替换 | Task、Session 通过 | Task、Session 通过 |
| DSH | Chat Completions | 中断替换 | Task、Session 通过 | Task、Session 通过 |

`TestSandboxRealModelControls` 和 `TestSandboxRealModelBrowser` 经实际 HTTP 创建入口、Podman 预检、正式配置投影和镜像内 Provider 发起请求。所有测试使用独立 SQLite 数据库、临时工作目录和合成文本，关闭内置技能和 Blackboard。测试端仅在指定私有网卡的临时端口接受携带单次测试令牌的模型请求，校验模型名并转发给 Windows 回环上的 Magpie。测试容器的 `NO_PROXY` 仅指定该临时服务的地址。模型密钥由 Magpie 管理。

- 收到模型响应流中的模型标识后，测试端在指定轮次暂停向 Provider 转发，留出排队和中断操作的时间。放行时原样转发模型生成的事件。用合成标签验证助手消息，时长包含测试端等待时间，不能用于比较推理速度。
- 检查忙时三条排队、重复提交、过期轮次、撤回与提前发送。依次核对后续消息的模型请求与对话记录。Stop 结算未发送项，Resume 在新容器内续接原生会话，并再次产生模型回答。
- 原版镜像下的浏览器用例驱动八个实际会话，覆盖页面刷新、提前发送、撤回、草稿和 Stop。桌面 Task 与窄屏 Session 使用相同的后端路径。
- 真实模型首轮在 Claude Code Task 和 Session 上触发 Stop 409。Podman 在停止超时后的回收阶段明确报告容器已处于 `exited`，daemon 将其按已停止处理。新增回归同时验证 `paused` 和权限错误继续返回失败。

同一份发布镜像只读挂载工作区编译的 `pentest-provider-bridge` 后，八组 API 和八组浏览器验收也全部通过。Claude Code 继续使用镜像内的独立 SDK Bridge。最终四轮共通过 32 个子用例。各轮使用默认 Windows 临时目录，结束后 `podman ps -a` 为空。

新版 API 验收为每个组合核对九次目标模型响应流，合计 72 次。每组在对话记录的 `message` 类型、`assistant` 角色中匹配六条独立答案，合计 48 条。另三次请求用于中断、Stop 和异常退出。恢复后再次发送并核对结果，再强制终止新建的测试容器。待发项结算为失败，检查发送标记为空，并按容器 ID 确认实例已删除。新版 Chromium 验收另核对八条初始助手答案。

严格核验阶段，Codex 和 Claude Code 的 Task 曾在 30 秒内缺少预期的恢复答案。Task 恢复提示包含原始目标及新指令。复跑时测试文本明确要求以最后一个标签为准，等待最终回答的时限与代理请求时限统一为 90 秒。最终验收保留对原生会话标识、容器更换和助手最终消息的独立检查。

## 复跑

在项目根目录执行。`T3_CHECKOUT`、`ORCA_CHECKOUT`、`PASEO_CHECKOUT` 指向上表的三个本地源码目录。`CODEX_BINARY` 指向原生可执行文件。命令使用 PowerShell 环境变量语法。

```powershell
npm --prefix web ci
node verification/runtime-steering/reference-probes.mjs $env:T3_CHECKOUT $env:ORCA_CHECKOUT $env:PASEO_CHECKOUT
python -I verification/runtime-steering/codex_probe.py $env:CODEX_BINARY
python -I verification/runtime-steering/check.py --self-test
npm --prefix web run build
npm --prefix web run lint
npm --prefix web test -- --maxWorkers=4
$env:CYBERPENDA_QUEUE_BROWSER='1'
go test ./internal/daemon -count=1 -run '^TestRuntimeTurnQueueBrowser$' -v
```

浏览器验证使用 Playwright 的 Chromium。以下命令在构建前端后运行真实容器验收。第一轮使用发布镜像自带的程序。第二轮把当前源码编译出的 Linux Bridge 只读挂载到该镜像中。相同镜像可用上表的 Linux 摘要固定。

```powershell
$env:PENTEST_CONTAINER_CLI = 'podman'
$env:PENTEST_SANDBOX_IMAGE = 'ghcr.io/n1majne3/cyberpenda-sandbox:latest'
podman pull --platform linux/amd64 $env:PENTEST_SANDBOX_IMAGE
podman image inspect $env:PENTEST_SANDBOX_IMAGE --format '{{.Digest}}'
$env:CYBERPENDA_QUEUE_BROWSER = '1'
$env:CYBERPENDA_QUEUE_SANDBOX = '1'
$env:CYBERPENDA_QUEUE_BRIDGE = $null
$pattern = '^TestSandbox(RuntimeTurnQueue(BrowserLive|Live)|ProviderLifecycleLive)$'
go test ./internal/daemon -run $pattern -count=1 -timeout=5m -v
$env:CYBERPENDA_QUEUE_BRIDGE = Join-Path $env:TEMP 'pentest-provider-bridge-linux-amd64'
python -c 'import os, subprocess; subprocess.run(["go", "build", "-trimpath", "-o", os.environ["CYBERPENDA_QUEUE_BRIDGE"], "./cmd/pentest-provider-bridge"], env=dict(os.environ, GOOS="linux", GOARCH="amd64", CGO_ENABLED="0"), check=True)'
go test ./internal/daemon -run $pattern -count=1 -timeout=5m -v
```

真实模型验收沿用上面的镜像与浏览器变量。Magpie 在 `127.0.0.1:3425` 运行。`CYBERPENDA_QUEUE_BIND` 取容器能访问的 Windows WSL 虚拟网卡 IPv4 地址。将 `LITELLM_MODEL` 设为 Magpie 清单里去掉 `litellm/` 前缀的模型名称。用下一段命令运行镜像自带的 Bridge，指定 `CYBERPENDA_QUEUE_BRIDGE` 后可以复验本地构建。

```powershell
$env:CYBERPENDA_QUEUE_BRIDGE = $null
$env:CYBERPENDA_QUEUE_BIND = Get-NetIPAddress -AddressFamily IPv4 -InterfaceAlias '*WSL*' | Select-Object -First 1 -ExpandProperty IPAddress
$env:CYBERPENDA_QUEUE_MODEL = 'litellm/' + $env:LITELLM_MODEL
go test ./internal/daemon -run '^TestSandboxRealModel(Controls|Browser)$' -count=1 -timeout=30m -v
```

Windows 默认临时目录曾使控制套接字路径超过系统上限，Task 启动报 `bind: invalid argument`。daemon 使用较短的随机目录前缀后，Windows 默认路径的 37 项顶层回归通过。Linux 上对 daemon、runtime、Provider Bridge 和 steering 运行 `-race`，123 项顶层用例通过。Linux 竞态验证需要 GCC。

```sh
go test -race ./internal/daemon ./internal/runtime ./internal/steering ./internal/task ./internal/session -count=1 -run '^Test(NextTurnQueue|QueueRestart|ProviderDisconnect|CodexReplacementCannot|CodexProviderSession|SettleOwner|AcceptAssigns|ServerCloseDrainsInFlightProviderSteer|PiSessionSteer|SandboxSteerConfirmsContainerExitBeforeNativeResume|LatestTurnSelection|NoProgressRecovery|SessionNoProgress|NativeSteer|ProviderSessionStop)'
```

前端 117 个文件的 820 项测试通过。TLC 探索三消息队列模型的 297 个状态和运行时模型的 222 个状态。九个负向变体都触发预期错误。原有替换顺序测试曾漏检跳过等待的变体。改用 Go `testing/synctest` 后，测试在发出结束事件前等待执行线程阻塞，能够稳定暴露提前替换。

Linux 六包回归的首次运行有 851 项顶层测试通过、5 项跳过、34 项失败。Ubuntu 缺少 Docker。用 `go test -overlay` 还原基线源文件后复跑 34 项，失败集合相同。随后仅对五个临时测试夹具文件使用仓库的 `ReadySandboxPreflightProbeForTest`，34 项全部通过。真实容器验证见上文。三个参考桌面产品的同条件对照仍待进行。

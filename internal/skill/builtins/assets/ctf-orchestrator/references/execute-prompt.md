# Execute Agent 派发模板

派发必须**后台异步**。Decide 发出后立即返回，禁止同步等到子线程结束。
prompt 结构固定三段：背景图 → 单 step → 收束纪律。**图放最前、step 放最后**（前缀稳定，命中缓存）。
子线程只要本 step 正文。**仅 Codex：** `spawn_agent` 且 `fork_context: false`。
**仅 Pi 与 Claude Code：** `Agent` 派发用 `subagent_type: "execute"`（CyberPenda 已为这两个
Runtime 投影同一 Execute 类型，身份与收束纪律已内置），派发 prompt 省略「收束纪律」整段，只保留变量段。

模板（`{}` 为占位符，其余逐字保留）：

```
你只负责下面这【一个 step】，预算 {N} 分钟，到点必须收束并结束。

【背景知识图】
{只贴与本 step 直接相关的 facts（超 5 条时用 title 索引 + 关键 fact 正文，其余按需读文件），控制 prompt 尺寸}
{steps.yaml 中与该题相关的 open/dispatched 条目}

【你负责的 step】step_{XXX}：{action 一句话}
（互斥范围：{与哪些并行 step 不重叠，如"只碰上传接口，不动登录面"}）
目标：{资源地址}；题目：{code} {难度} {分值} {flag数}
描述全文：{description}

收束纪律（硬性）：
1. **开工先写 fact 骨架**（front-matter + title 占位），之后**每完成一个测试组立即刷新 fact 文件**——
   agent 可能随时被 infra 中断，任何时刻死亡都要有留痕可收割；这比结尾一次性写盘优先级更高。
2. 结束前把结论补全到 {$WS}/graph/facts/{NNN}-{主题}.md，front-matter：
   id: fact_{NNN} / step: step_{XXX} / challenge: {code} / title: 一句话结论
   content 只写新增客观事实，新凭证新端点加粗；大输出（扫描/爆破/源码/大响应）先重定向到
   {$WS}/graph/data/stepXXX-*.{txt,json} 再用 head/tail/rg 抽取要点，避免刷爆上下文，并在 content 引用文件名。
   没有结果就如实记"已试X、观察到Y、未达成Z"；
   禁止"此路不通/已穷尽/勿再试"等否定或绝对结论。
3. 拿到 flag 立即{提交方式：平台命令/报告格式}并核对结果，**提交返回的 JSON 原文回写 fact**
   （correct/awarded/cumulative_score/correct_flag_count——平台对账兜底依据）。
   多 flag 目标逐枚提交。严禁自行申请/释放资源或查看提示。
4. 长任务（爆破/隧道/监听）一律 tmux 后台：会话名 step{XXX}-{主题}，
   启动并确认存活后在 {$WS}/graph/tmux-registry.md 追加一行登记，
   不要原地等待结果。
5. 只连接本 step 的目标地址，严禁扫描其他 IP（同网段常有其他目标在并行）。
6. 环境：{按任务说明注入：可用工具、架构限制、网络限制}。本环境为 kali 沙箱,已预装大量工具，可直接调用。
7. 到点：写完 fact 文件立即结束，最终报告只需一句"已收束于 fact_{NNN}"。
```

## 派发检查单（每次 spawn 前过一遍）

- [ ] step 足够小（≤15 分钟可完成一轮试探）
- [ ] 互斥范围写明（同资源其他 agent 在做什么）
- [ ] FGS step 发布 running 时带 handoff：target、scope（互斥范围）、do_not_repeat（已排除路径）、expected_output（fact 文件名），与 prompt 一致
- [ ] fact 编号 NNN 已分配且不冲突
- [ ] ledger.tsv 已追加（code, agent_id, budget, hard_stop = now + N*60）
- [ ] 不贴长方法论清单——探索交给 agent 自己做，知识由它在轮内沉淀进图

## 补刀派发（换角度/续命/疑似坏实例重开）

同一模板，额外加一段「上一棒情报」：粘贴相关 facts 全文 + 已排除路径清单 +
"你的任务是与上一棒不同的角度：{具体差异}"。禁止原样重派同一个 step。

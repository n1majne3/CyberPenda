# Finding 图片证据

## 状态

已接受,2026-12-15。

## 背景

结构化 Finding 已有 Evidence 字段和 managed Artifact Root,但只支持文本快照或外部 artifact 引用。Web 测试经常需要把无头浏览器截图作为可审计 proof。ADR 0049 删除 legacy Blackboard v2 evidence retention 时没有把该能力迁入 Finding。Base64 图片不应进入 FGS Fact 或 Finding 长文本:它会扩大 prompt、SQLite 和导出文本,并削弱 artifact 完整性边界。

## 决定

1. Finding 图片证据使用现有 `project_finding_evidence` 行表达,不新增 SQLite schema。`artifact_type` 为 `browser_screenshot`,`media_type` 记录 PNG、JPEG 或 GIF,`artifact_ref`、`sha256` 和 `size` 指向 managed Artifact Root 中的内容寻址文件。
2. Runtime 和操作员通过 multipart `POST /api/v2/projects/{project}/findings/{finding}/evidence/image` 上传图片。操作员 UI 使用对应的非 v2 operator route。服务端按内容 sniff 图片类型;SVG 和其他类型被拒绝。单个图片上限为 5 MiB,解码尺寸最多 25,000,000 像素。
3. 图片文件保存在 `findings/{project}/{finding}/{sha256}.{ext}`。默认 Evidence ID 是 `image-{sha256[:16]}`,相同图片和相同 metadata 的重复上传是幂等追加。Evidence 仍遵循现有 immutable evidence 规则。
4. Web UI 通过 authenticated artifact route 内联显示图片。Report HTML 只在 artifact 路径、媒体类型和 SHA-256 全部验证一致后,把图片嵌入为 data URL;artifact 引用和 digest 仍显示。这样可以生成自包含 HTML/PDF,同时不执行 SVG 或远程图片。
5. `pentestctl findings attach-image --finding-id FINDING --file IMAGE --summary TEXT` 是 Runtime 的正式写入路径。Sandbox Browser 继续使用 `agent-browser`;Runtime instructions 明确截图保存和 attach 工作流。图片二进制不得写入 FGS Fact、Finding proof 文本或 base64 prompt 内容。

## 结果

- Agent 可以把无头浏览器截图作为不可变 Finding proof,操作员能在 Finding detail 和报告中直接看到图片。
- artifact 内容寻址、 owning Finding 路径约束和 digest 校验防止 evidence 记录指向其他 Project 或被替换的文件。
- 现有 Finding Evidence schema、Trusted Origin 和 Continuation Interface authority 继续适用;没有数据库迁移。
- 图片删除、缩略图、超大多图报告裁剪、通用二进制 evidence 和 SVG 支持暂不承诺。

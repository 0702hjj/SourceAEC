# 原生 Go 编辑 API

公共入口为 Go 网关 `/api/v1/models/{id}`，响应使用 `{code,message,data}`。
下表路径相对该模型入口。不存在独立 Python 编辑服务。

| 方法 | 路径 | 行为 |
| --- | --- | --- |
| GET / PUT | /script | 当前源脚本 / 全量源码、PARAMS 或精确 patch 修改 |
| GET | /script/params | 读取字面量 PARAMS |
| POST | /script/undo、/script/redo、/script/discard | 十步暂存历史 |
| POST | /script/run | 沙箱执行并发布当前产物 |
| POST | /script/save | 执行并保存不可变版本及源码历史引用 |
| POST | /script/rollback | 以版本源码恢复当前模型 |
| GET | /scripts | 脚本版本列表 |
| GET | /edit/versions | 产品版本及当前版本 |
| POST | /script/diff | 版本间源文本与参数对比 |
| GET | /script/staging/diff | 暂存步对比，from/to 查询参数 |
| POST | /edit/diff | 产品版本间结构对比 |
| GET | /script/locate | 可选源 map 定位，IFC 用 guid，DXF 用 key |
| POST | /script/edit-call | 标量参数绑定或覆盖编辑 |
| GET / PUT | /notebooks | 读取/更新包装脚本声明的 notebook 源文件 |
| GET | /git | 分支与提交状态 |
| POST | /git/branches、/git/checkout、/git/merge | 分支操作 |
| POST | /edit/diff-upload | multipart file，比较上传文档并记录 USER 来源 |

PUT body 为 script、params、patch 三选一。全量源码和参数修改可携带 baseRevision；
patch 必须提供它，且基准必须与当前源码 SHA-256 完全相同，过期返回 409。
patch 包含 1–128 个 `{start,end,text}`，使用原始 UTF-8 源码的字节位置，
start 包含、end 不包含；必须有序、不重叠且不切开字符。生成源码最多 1 MiB，
失败不修改暂存；成功与普通编辑共用撤销/重做。平台不猜测相似上下文或模糊应用 patch。

例如 `PARAMS = {}\n` 的 `{}` 位于字节 `[9,11)`，可在当前 revision 上提交：

```json
{"baseRevision":"<当前源码 SHA-256>","patch":[{"start":9,"end":11,"text":"{'width': 80}"}]}
```

保存 body 可有 note、source（human/ai）；rollback body 为 version。
保存返回 `version` 与 `historyRevision`，后者是 `r_` 开头的历史 ID，不是 Git SHA。
Git 查询或分支操作会按需物化真实 Git 提交；若物化失败，保存版本仍然有效，可重试查询。
产品 diff body 为 base 与 target，target 可用 current。


分支创建、切换和合并可携带 `baseRevision`，含义同样是当前暂存源的 SHA-256。
提供时会在一致捕获和应用前校验，过期返回 409，不应用分支动作或替换较新源。
省略字段的旧调用继续可用；建议修改前读取当前 revision 并显式携带。
Git 工作容量或源字节预算不足返回 429，归还后可重试；已提交的历史投影批次保留。

运行时脚本必须有顶层字面量 PARAMS，输出路径是第一个进程参数。无平台 Python SDK。可选源 map 在 SOURCEAEC_MAP_OUT 输出，格式为
`{"map":{"entity-key":{"line":12,"origin":"declared"}}}`；摘要由 Go 绑定。IFC map key 使用 GlobalId，DXF 使用实体 XDATA key。

IFC 对比由 Go 读取 STEP 属性与相关属性定义，按 GlobalId 匹配；这不是完整 IFC
语义/合规分析引擎。DXF 按稳定 key 或无 key 内容匹配。
脚本错误、冲突、运行限额和环境不可用分别返回相应 API 错误。

`GET /notebooks` 返回当前包装脚本（暂存优先）声明的 notebook 源文件：path、sha256、
字节数、content，以及 adapter、reuse、声明来源（staging 或 script）、项目与声明的
skill-work 根。`include=modules` 附带声明根内的本地 `.py` 模块。
`PUT /notebooks` 接受 `{path, content, baseHash}`，把新内容写回共享项目输入；
baseHash 必须是当前内容的 SHA-256，不匹配返回 409。路径必须是已声明的 notebook 或
声明根内的本地 `.py` 模块，越界、未声明、缺失和超限分别返回明确错误。写入立即对
下一次执行生效，模型保存与归档 inputs 的语义不变。

[运行时限制](/architecture/sandbox)、[存储](/architecture/storage)。

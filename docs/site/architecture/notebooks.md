# 可选 Notebook 缓存

模型包装脚本可调用外部 SimpleCADAPI notebook，并自行导出 IFC 或 ASCII DXF。
SourceAEC 不增加产品格式、不复制 SDK，也不保存 Python 内存栈或逐 cell 崩溃检查点。
当前适配经过 SimpleCADAPI `2.3.0.post1` 验证；SDK 仍是管理员安装的外部几何依赖。
该版本需要 marimo `0.25.x`（固定 `0.25.2`）：marimo 0.26 会破坏 `run_notebook`。

## 显式声明

在模型包装脚本的 PEP 723 头部声明：

```toml
# 放入 # /// script ... # /// 注释块内，各行加 # 前缀。
[tool.sourceaec.notebook]
adapter = "simplecadapi-v1"  # 或 "simplecadapi-v2"，见下节
notebooks = ["skill-work/project/part.py"]
reuse = "declared"
```

最多声明 16 个项目输入 `.py` 文件。路径必须与捕获输入中的相对路径完全一致，
在沙箱中从 `/inputs/` 读取。包装脚本负责调用外部 SDK 并写入正常产品输出路径。
`reuse="declared"` 是作者对依赖与副作用可安全复用的显式声明；缺省或 `never` 不恢复/持久化缓存。
动态导入、时钟、随机数和未声明文件不能据此获得确定性保证；不能证明安全时使用 `never` 或 SDK `cache=False`。

## 适配器选择

`adapter` 决定缓存包的兼容语义，只有两个取值：

| 适配器 | 兼容身份 | 失效粒度 |
| --- | --- | --- |
| `simplecadapi-v1` | 包装脚本 + 环境 seal + 全部非 notebook 输入 | 整体：任一项变化即全部失效 |
| `simplecadapi-v2` | 适配器 + 环境 seal + 声明的 notebook 路径 | cell 级：由外部 SDK 的 per-cell 依赖摘要决定 |

v1 保持保守语义：包装脚本改动或任何非 notebook 输入改动都会让整个缓存包失效，
所有 cell 重跑。v2 只把适配器、环境 seal 和声明的 notebook 路径写入兼容身份，
包装脚本改动与项目输入改动仍可恢复缓存包，由 SimpleCADAPI `2.3` 的 per-cell 依赖摘要
决定哪些 cell 失效：notebook 旁边的本地模块和 `use` 的子 notebook 按 cell 粒度失效，
未受影响的 cell 保持 `cached`。

v2 需要 SimpleCADAPI `2.3+`（含 per-cell 依赖摘要）与 marimo `0.25.x`，
并要求作者声明依赖：

- 本地模块与子 notebook 由 SDK 静态分析跟踪，修改后只重算依赖它们的 cell；
- `[tool.simplecadapi] inputs` 中声明的项目文件被所有 cell 依赖，
  它们的改动会保守地让全部 cell 失效，不精确到相邻 cell；
- 动态 import（`importlib`、`__import__`）与未声明的文件不被 SDK 跟踪，
  它们的变化不会让任何 cell 失效，也不能据此获得确定性保证。

环境内容、适配器或声明路径变化仍然整体失效：适配器与地址空间预算都在环境 seal 里，
声明路径决定 SDK 的状态目录与缓存签名密钥位置，因而密钥位置稳定。

不能证明依赖已被声明时使用 `simplecadapi-v1`，或在 SDK 调用里使用 `cache=False`。

前端参数表单改的是包装脚本里的参数字面量。v2 的 per-cell 复用只在该值被包装脚本作为
`run_notebook(..., overrides=...)` 传入时成立：被覆盖的 cell 记为 `skipped`，只有读取该值的
cell 重算，其余 cell 保持 `cached`。如果包装脚本把参数写进 notebook 源码再运行，
失效改由 SDK 的代码/依赖摘要决定（改动的 cell 及其下游重算），override 路径不再参与，
包装脚本要自己保证源码与参数一致。

## 源文件读写 API

前端可以直接读写模型声明的 notebook 源文件，用于编辑 cell 与本地模块：

- `GET /api/v1/models/{id}/notebooks` 返回当前包装脚本声明的 notebook 源文件与元数据：
  `path`、`sha256`、字节数、`content`，以及 `adapter`、`reuse`、声明来源
  （`staging` 或 `script`）、项目与声明的 skill-work 根。`include=modules` 时附带
  声明根内的本地 `.py` 模块。
- `PUT /api/v1/models/{id}/notebooks` 接受 `{path, content, baseHash}`，把新内容写回
  共享项目输入。`baseHash` 是当前内容的 SHA-256，不匹配返回 409；未声明、越界、
  缺失和超限分别返回明确错误，内容上限 256 KiB。

声明优先取暂存脚本，其次是当前脚本，所以未提交的包装脚本改动会改变 API 看到的声明。
声明了但项目输入里没有的文件是明确错误，不是空文件。

路径边界是共享项目输入的边界：可写路径必须是已声明的 notebook，或声明的 skill-work
根内的本地 `.py` 模块。根是声明 notebook 的公共祖先目录，且不会高于模型自己的
`skill-work/<project>` 根；保留的 `__marimo__` 目录不接受写入。

写入直接落到共享项目输入，因此下一次执行读到新内容，同一项目下其他模型也会读到它；
这不是模型版本机制，模型保存与归档 inputs 的语义不变。notebook 源码改动不改变缓存包的
兼容身份，所以增量适配器只失效受影响的 cell，其余 cell 保持 `cached`。

## 隔离与数据流

```mermaid
flowchart LR
    PG[(同模型 PostgreSQL generation)] --> COPY[摘要校验 / 私有缓存副本]
    COPY --> SANDBOX[bubblewrap / 固定只读 inputs]
    SANDBOX --> SDK[用户包装脚本 / 外部 SDK]
    SDK --> REPORT[完整返回报告 / 产物与环境检查]
    REPORT --> PACK[有界缓存包 / Go 不读取 pickle]
    PACK --> COMMIT[模型发布或 geometry checkpoint 同事务]
    COMMIT --> PG
```

只有声明 notebook 父目录下的 `__marimo__` 被挂载为本次尝试的私有可写目录。
不接受上传到这些保留路径的缓存；每次尝试各自复制，SDK 清理不会影响其他并发尝试。
缓存只在同数据库命名空间、同模型内恢复，不在模型之间共享 pickle。

沙箱把 `XDG_STATE_HOME` 指向第一个声明根目录（`/inputs/<declared root>`）。
外部运行时在此保存缓存条目签名密钥；密钥随模型作用域缓存包一起打包和恢复，
因此新沙箱不会重新生成密钥、恢复的 cell 仍能验签命中。该密钥只随模型缓存包存在，
不落在用户输入路径或主机共享路径上，签名校验始终保持开启。

v1 的缓存兼容身份包含包装脚本、环境内容摘要、管理员地址空间预算、适配版本和所有非 notebook 输入。
声明 notebook 的代码修改交由外部 SDK 根据代码/依赖/值决定失效；不能把 SDK cell key 当永久业务 ID。
模块或输入变化在 v1 下保守全部失效。环境或适配版本变化不会复用旧缓存。
v2 的兼容身份只含适配器、环境内容摘要和声明的 notebook 路径，
包装脚本与项目输入变化仍恢复缓存包，cell 失效交给 SDK 的 per-cell 依赖摘要。

## 完整完成报告

包装脚本在 SDK 完整返回后，将 JSON 写入 `SOURCEAEC_NOTEBOOK_REPORT`：

```json
{
  "version": 1,
  "notebooks": [{
    "path": "skill-work/project/part.py",
    "sha256": "<捕获 notebook 源字节的 64 位小写 SHA-256>",
    "definition": "sha256:<SDK definition.content_hash 的 64 位摘要>",
    "cells": [{"key": "<SDK cell key>", "status": "ran"}]
  }]
}
```

每个声明文件都需要一条报告。cell 状态为 `ran`、`cached` 或 `skipped`，总数最多 10000；
报告最多 1 MiB。Go 校验路径/源摘要/报告结构、产物、源映射及执行前后环境，再接受缓存。
`current.build.json` 和版本构建记录保存缓存状态、兼容/代际身份、报告摘要、cell 计数与 notebook definition 摘要。
构建记录里的 `notebook.adapter` 是本次运行的适配器，`notebook.policy` 是缓存包格式策略
（对所有适配器固定为 `simplecadapi-v1`）。
`restored` 仅表示恢复了缓存包，实际命中数以 SDK 的 `cached` 计数为准；
`missing`、`incompatible`、`corrupt`、`unavailable` 或 `disabled` 解释冷执行原因。

`POST /api/v1/models/{id}/script/run`、`POST /api/v1/models/{id}/script/save` 与
`POST /api/v1/models/{id}/script/rollback` 的响应
在本次执行产生 notebook 报告时附带可选的 `notebook` 字段，内容与构建记录里的
`notebook` 对象一致：适配器、缓存状态、cell 计数（`ran`/`cached`/`skipped`）、
声明 notebook 的路径与源/definition 摘要、报告摘要；产生缓存包时还带兼容与代际身份。
回滚会重放该版本脚本，因此摘要反映这次回滚执行，而不是上一次执行的缓存状态。
未使用 notebook 的产品不返回该字段。

报告是受校验的执行输出，不是工程合规或任意脚本副作用的认证。
损坏或缺失缓存执行完整脚本；不得跳过必需工作。

## 缓存的成本与收益

缓存利用 cell 级复用来减少几何计算，不是通用的加速保证：恢复缓存包仍要付出
反序列化、验签与包传输的开销。cell 很小或计算很便宜时，这部分开销可能抵消甚至
超过省下的几何计算，整体耗时未必更短，缓存命中数多也不等于更快。收益取决于模型
的实际形状，应在真实模型上测量后再决定是否启用，不要用合成样例的结论推断。

## 生命周期与资源

缓存包最多 64 MiB、4096 个普通文件、1 MiB 清单，并有遍历、路径、长度及逐文件摘要限制。
Go 不反序列化 pickle。包与当前引用在受模型锁/ownership fence 保护的事务中提交；
切换引用后清理未引用 generation。执行先物化私有副本，再归还 SQL 连接，不持连接运行 SDK。

同步 run/save 在产物发布事务接受缓存；持久工作流在 geometry checkpoint 事务接受缓存。
进程在检查点前中断，整个未完成脚本仍可能重做；检查点后的产品恢复沿用原工作流发布契约。
模型删除同时清理缓存。每模型保留当前 generation，不提供跨模型总磁盘或 PG RSS 配额。
三份完整构建名额仍共享；缓存包字节与 SDK 原生内存应计入容量规划。

默认地址空间仍为 1 GiB。管理员可设置 `SOURCEAEC_NOTEBOOK_AS_BYTES`（十进制字节，64 MiB–8 GiB），
仅对显式 notebook 执行生效；无效配置拒绝执行。该值是地址空间限制，不是 RSS 配额。
更改预算会使冻结环境身份改变，旧定义需要重新提交；客户端不能在请求中提高此上限。
SDK 的实际依赖可能需要更高预算，部署前应使用专用数据库执行 `scripts/test_notebook_integration.sh`，
提供 `SOURCEAEC_TEST_NOTEBOOK_PYTHON`；脚本校验发布的固定 SDK（SimpleCADAPI `2.3.0.post1` 与 marimo `0.25.x`）、
真实冷/热/局部修改等价、并发与恢复。

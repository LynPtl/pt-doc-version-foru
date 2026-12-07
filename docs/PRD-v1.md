# 文档存档 v1.0（重置版）

> 取代 v0.3.2。v0.3.2 的助手优先、零配置、MCP 自动安装、LibreOffice 预览等设计不再作为主线。

## 1. 一句话

给非技术文员的**本地文档存档工具**：一个 exe、一个本机页面、一条可读的版本历史；默认纯脚本运算，可选接任意 OpenAI 兼容端点。

## 2. 为什么重置

v0.3.2 为了让 WorkBuddy 里的对话能驱动一切，堆了这些耦合：

- 页面按钮只能复制指令，让用户去助手粘贴；
- 安装器自动改写 pi / Claude / omp 的 MCP 配置；
- MCP 引导模式（get_started / configure）把配置流程塞进对话；
- LibreOffice 350 MB 预览引擎和镜像/下载/自检链路；
- 为了让助手写说明，页面永远缺一个"模型"。

这些都在迁就助手运行时。v1.0 反过来：**页面自己把事做完，模型是可选项，助手是可选入口。**

## 3. 核心原则

1. **页面自足**：存档、说明、历史、回滚、对比、合并、容量都能在页面完成，不复制指令、不跳助手。
2. **纯本地默认**：不填模型就只做确定性计算（规则说明、段落 diff、统计、预览）；一个字节不出本机（Gitee 同步除外）。
3. **模型可选**：任何 OpenAI 兼容端点，云端或 `http://127.0.0.1:11434/v1` 都一样；调用失败一律回落脚本，不让存档失败。
4. **助手可选**：MCP 服务保留，但只手动配置；不再自动写任何客户端的配置文件。
5. **历史不可改写**：回滚产生新版本；并行稿靠人工合并后登记。

## 4. 保留 / 删除 / 暂缓

### 保留

| 能力 | 说明 |
|---|---|
| 本地 git 历史 + Gitee 分片 | 存储核心；多端接续、异地备份 |
| 存档 / 历史 / 回滚 | `checkin` / `log` / `restore` |
| 并行稿 | `import` / `compare` / `merge`，人工合并后登记 |
| 本机页面 | 文件树、时间线、HTML 预览、差异、对比、合并、容量 |
| 可选模型 | 设置页填 Base/Model/Key；DPAPI 存 key；测试连接；回落规则 |
| 容量与归档 | 分片阈值、90%/95% 护栏、导出归档 |
| MCP 服务 | `docvault mcp`，手动配置；不再有引导模式 |
| 沙箱 | `docvault sandbox`，开发与演示用 |

### 删除

| 删除项 | 原因 |
|---|---|
| `docvault install` / `uninstall` / `internal/install` | 自动改写助手配置，迁就 WorkBuddy |
| MCP 引导模式（`get_started` / `configure`、`NewLazy`） | 配置不该发生在对话里 |
| 页面「让助手存档」「让助手解释这版」+ 剪贴板桥 | 页面自足后不需要 |
| LibreOffice / PDF：`officeinstall`、`office` 命令、PDF 预览与缓存、`安装预览引擎.bat` | 350 MB 可选重依赖；内置 HTML 已覆盖 |
| `internal/render/office.go` 与相关测试 | 同上 |
| README/PRD 中的助手优先 onboarding | 重写 |

### 暂缓

| 事项 | 说明 |
|---|---|
| 知识检索 / 问答 | 索引与 `search_docs` 方案保留；v1.0 先把版本与说明跑顺，检索下一阶段再做 |
| MCP Apps / 对话内嵌 UI | WorkBuddy 只在 Buddy 应用体系里支持，暂不投入 |
| 自动存档（cron / 文件监听） | 明确的非目标；用户手动或一句话存档 |

## 5. 新交互

### 存档

1. 点「存档」→ `prepare` 列出改动文件、段落统计、建议说明。
2. 每条说明可改；确认后逐文件 `checkin`。
3. 没配模型时说明是规则句；配了模型则用模型写，失败回落规则，并标明「本次用了本地规则」。

### 设置

| 字段 | 行为 |
|---|---|
| Base URL | 留空 = 纯脚本；填 `.../v1` = 走模型 |
| Model | 模型名（本地模型也填） |
| API Key | 可空；空时不发 `Authorization` |
| 测试连接 | 发一条最小请求，显示成功/失败原因 |
| 状态 | `当前：本地规则` / `当前：已接 <host> / <model>` |

配置位置：`.docvault/settings.json`（Base/Model），key 用现有 `internal/cred` 的 DPAPI 存储；环境变量 `DOCVAULT_LLM_BASE/MODEL/KEY` 仍可覆盖，供 IT 预配。

### 隐私

设置页写明：只有填了 Base URL 才会外发，且只发段落差异/检索片段，不发整份文件；留空则不出本机。

## 6. 命令变化

保留：`init` `checkin` `prepare` `log` `restore` `lines` `import` `compare` `merge` `status` `usage` `pull` `sync` `mcp` `config` `ui` `sandbox` `doctor` `archive`

新增：`llm set|status|test|clear`（IT 预配；普通用户在页面设置）

删除：`install` `uninstall` `office`

`docvault mcp` 在未初始化的工作区直接报错，不再进入引导模式。

## 7. 验收

- 全新目录：`init` → 放文件 → 页面「存档」（改说明）→ 历史 → 回滚，全程不打开助手。
- 不配模型：说明是规则句；存档成功；无任何外发请求。
- 配一个错误 endpoint：存档仍成功，说明回落规则，页面提示「模型不可用」。
- 配本地 Ollama：说明由模型生成；断网不影响存档。
- 删掉 `.docvault/settings.json` 与 `cred`：页面回到「本地规则」，功能不坏。
- `go build ./...`、`go test ./...` 通过；页面实跑一遍。

## 8. 非目标

- 不调用任何助手运行时（WorkBuddy 本地助理 API、反向代理、封号风险）。
- 不自动安装/改写助手配置。
- 不做 LibreOffice 分发与安装。
- 不做 MCP Apps、Buddy 应用、自动存档 cron。
- 不做 docx 自动合并。

# 文档存档（docvault）

给非技术文员的本地文档存档工具：**一个 exe、一个本机页面、一条可读的版本历史**。

默认纯本地脚本运算：规则说明、段落 diff、关键词检索、预览、回滚，不联网、不调模型。
想要更聪明的说明，在页面「设置」里填一个 OpenAI 兼容端点即可；不填也能完整使用。

没有服务端、没有数据库。历史存在本机 git 仓库里，可选备份到 Gitee 私有仓。

## 快速开始

```bash
docvault init --name "王小明" --email "wxm@example.com"
docvault ui
```

或双击压缩包里的 `启动.bat`。

页面里：左边选文件 → 右边看历史；点「存档」列出改动文件和建议说明，**说明可以逐条改**，确认后写入新版本。

## 它能做什么

| 能力 | 说明 |
|---|---|
| 存档 | 一次多个文件；先 `prepare` 出建议说明，可改后确认 |
| 历史 | 一条时间线：时间、说明、版本号；不是一摞文件名 |
| 回滚 | 恢复旧版本并记为新版本，历史永不被改写 |
| 并行稿 | 导入同事的稿子、三方段落对比、人工合并后登记 |
| 预览 | 内置 HTML 渲染（标题、加粗、表格、图片、分页符），零依赖 |
| 检索 | 本地关键词检索（后续加，纯脚本） |
| 容量 | 分片阈值、90% 提示、95% 拒存；可导出归档 |
| 可选模型 | 任意 OpenAI 兼容端点；失败自动回落规则，不让存档失败 |

## 可选模型

页面右上角「设置」：

| 字段 | 说明 |
|---|---|
| Base URL | 留空 = 纯脚本；填 `.../v1` 才走模型 |
| Model | 模型名，本地模型也填（如 `qwen2.5:7b`） |
| API Key | 可空；空的时候不发 `Authorization` |

- 本地模型：Base 填 `http://127.0.0.1:11434/v1`，模型填 Ollama 里的名字。
- 云端：DeepSeek / 通义 / 智谱 / Kimi 等，Base 填它们的 `/v1` 地址。
- Key 用 Windows DPAPI 加密保存在 `.docvault/llmcred`，只有当前 Windows 用户能解密。
- 只有填了 Base 才会外发，且只发段落差异/检索片段，不发整份文件；留空就一个字节都不出本机（Gitee 同步除外）。
- IT 可以用环境变量预配，优先级高于页面：`DOCVAULT_LLM_BASE` / `MODEL` / `KEY`。

## 接 Gitee（可选）

```bash
set DOCVAULT_TOKEN=私人令牌
docvault init --name "王小明" --email "wxm@example.com" \
  --gitee-user 账号 --prefix docs --used-mb 0
```

- 自动创建私有仓 `docs-001`；写到 450 MB 自动封存、建下一个仓，用户无感。
- 令牌用 DPAPI 加密保存在 `.docvault/cred`；`state.json` 与日志里没有明文。
- 换机器用同一个令牌配置，会接上已有仓库，不另起一条链。
- 每次打开自动拉取；两边同时改同一份文件时会拒绝覆盖，提示先 `pull`。

## 命令一览

| 命令 | 用途 |
|---|---|
| `init` | 初始化工作目录，可选接 Gitee |
| `checkin [--note]` | 存档；省略说明则逐文件生成 |
| `prepare` | 只看会生成什么说明，不写库 |
| `log` | 文件历史 |
| `restore` | 回到某个版本（新提交） |
| `lines` | 列出版本线 |
| `import` | 导入外部稿为版本线 |
| `compare` | 三方段落对比 |
| `merge` | 用最终稿汇合 |
| `status` | 容量与仓库数 |
| `usage` | 账号占用（联网重测 / `--cached`） |
| `pull` / `sync` | 拉取 / 重试推送 |
| `ui` | 本机页面（默认 127.0.0.1:8787） |
| `mcp` | stdio MCP 服务（可选，手动配置） |
| `config` | 打印 MCP 客户端配置片段 |
| `sandbox` | 建一个可丢弃的演练环境 |
| `doctor` | 自检：配置、容量、令牌 |
| `archive` | 导出全部历史，自包含 |

`docvault mcp` 要求工作目录已初始化；未初始化会直接报错，不再进入引导模式。

## 工作目录结构

```
我的文档/
  合同/ 汇报/ …        ← 用户只看到这些
  .git                 ← 指针文件，指向当前分片仓
  .docvault/
    state.json         ← 分片状态、作者、容量基线（不含令牌）
    index.json         ← path → doc_id，丢失可从提交重建
    settings.json      ← 可选模型端点（不含 key）
    llmcred            ← 模型 key（DPAPI 加密）
    repos/docs-001/    ← 每个分片仓的完整仓库目录
```

## 为什么不要在这个目录里手跑 git 命令

工作区是**文档目录**，不是代码仓库。未存档的新文件在 git 看来是"未跟踪"，`git clean -fd` 会删掉用户的真实文档。回滚请用 `docvault restore` 或页面按钮。

## 安全

- Gitee 令牌与模型 key 都用 Windows DPAPI 加密，绑定当前 Windows 用户；换用户/换机器解不开。
- 本机页面绑定 `127.0.0.1` 并校验一次性访问密钥。
- 有测试锁定：令牌出现在状态文件里就算失败。
- 模型调用失败一律回落规则说明；存档永远不因模型不可用而失败。

## 开发

```bash
go build -o docvault.exe ./cmd/docvault
go test ./...
go vet ./...
```

`deploy.bat` 构建并同步到 `%USERPROFILE%\Documents\docvault-tools`；`package.ps1` 打发布包。

代码结构：

```
internal/store    go-git：直接构造 blob/tree/commit，不依赖工作区索引
internal/index    path → doc_id，可重建
internal/doc      docx/xlsx/pptx/txt 段落抽取
internal/diff     段落级差异
internal/note     规则说明 + OpenAI 兼容客户端
internal/remote   Gitee OpenAPI 建仓
internal/app      分片、容量、版本线、归档、锁、可选模型
internal/render   docx/xlsx/pptx → HTML（离线）
internal/mcp      stdio JSON-RPC，可选入口
internal/ui       本机页面
```

## 边界

- 不做 docx 自动合并：二进制无法可靠合并，工具只做对比与登记。
- 不做 LibreOffice/PDF 高保真预览：内置 HTML 已覆盖常用排版。
- 不自动安装/改写任何助手的 MCP 配置；不调用任何助手运行时。
- 不做自动存档（cron / 文件监听）。
- 只支持 Windows 10/11 x64 构建；macOS 需要重新编译。

重置后的产品定义见 [docs/PRD-v1.md](docs/PRD-v1.md)。

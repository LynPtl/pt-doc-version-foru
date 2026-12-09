# 文档存档（docvault）

<p align="center"><img src="assets/docvault-256.png" width="96" alt="docvault"></p>

给非技术文员的本地文档存档工具：**一个 exe、一个本机页面、一条可读的版本历史**。

默认纯本地脚本运算：规则说明、段落 diff、关键词检索、预览、回滚，不联网、不调模型。
想要更聪明的说明，在页面「设置」里填一个 OpenAI 兼容端点即可；不填也能完整使用。

没有服务端、没有数据库。历史存在本机 git 仓库里，可选备份到 Gitee 私有仓。

## 普通用户 / 开发

- **普通用户**：在 [GitHub Releases](https://github.com/LynPtl/pt-doc-version-foru/releases) 下载 `docvault-windows-x64.zip`，解压到任意可写文件夹，双击 `启动.exe` 使用；不需要 Go 或 git。
- **开发 / IT**：clone 本仓库，用 Go 构建或运行 `package.ps1` 打包；`docvault.exe` 是命令行入口。

## 快速开始

解压后双击 **`启动.exe`**，它会弹出一个对话框，里面是本机页面地址（**不会自动打开浏览器**）。
点「复制地址」（或按 Ctrl+C）复制地址，粘到任意浏览器打开即可；第一次打开会进引导页。
（它是一个没有控制台的 GUI 程序，出错弹中文对话框，所以不会出现 bat 那种乱码或一闪而过的窗口。）

**第一次用不需要敲命令**，页面上三件事：

| 项 | 说明 |
|---|---|
| 存档放在哪儿 | 选一个上级文件夹（默认是 `启动.exe` 所在目录），工具会在里面新建「我的文档」子目录；点「浏览…」选（弹窗里可新建、重命名），或改成任意完整路径，选过一次就记住了 |
| 只在这台电脑上存档 | 名字和邮箱——已按 Windows 账号预填，直接点「开始使用」 |
| 同时备份到 Gitee | 一个 Gitee 私人令牌；名字和邮箱从账号里自动读出来 |

填完这个文件夹就成了你的「我的文档」，历史里也从此记得每一版是谁存的。

要用命令行初始化（IT 批量部署）：

```bash
docvault init --name "王小明" --email "wxm@example.com"
docvault ui
```

页面里：左边选文件 → 右边看历史；点「存档」列出改动文件和建议说明，**逐份勾选、说明可改**，确认后写入新版本。右上「导入」从微信/邮件/U 盘拿稿，「打开目录」直接打开「我的文档」文件夹。

模型端点（让说明更像人话）在页面「设置」里配，不影响存档。

## 它能做什么

| 能力 | 说明 |
|---|---|
| 存档 | 一次多个文件；先 `prepare` 出建议说明，可勾选、可改后确认 |
| 导入 | 选文件、文件夹或新建目录；新建/覆盖，覆盖先备份，导入后自动记一版 |
| 删除 | 从本机工作区移除；历史保留，可在「已移除」里找回 |
| 多选 | 左侧勾选多份文件/文件夹，批量删除；在「已移除」里批量恢复 |
| 历史 | 一条时间线：时间、说明；版本号在悬停提示里，不是一摞文件名 |
| 回滚 | 恢复旧版本并记为新版本，历史永不被改写 |
| 预览 | 内置 HTML 渲染；检测到 LibreOffice 时自动升级为 PDF 高保真预览 |
| 检索 | 本地关键词检索（后续加，纯脚本） |
| 容量 | 分片阈值、90% 提示、95% 拒存；可导出归档 |
| 可选模型 | 任意 OpenAI 兼容端点，可随时关闭；失败自动回落规则，不让存档失败 |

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
- 设置里点「关闭模型接入」可以随时暂停外发；端点和 Key 会保留，重新启用即可，不用重填。

## 高保真预览（可选）

装了 LibreOffice，Word / Excel / PPT 的历史版本会按原排版转成 PDF 显示；没装就继续用内置 HTML，不影响存档和回滚。

- 本工具只检测，不自动下载/安装，也不改你的默认打开方式；WPS、Office 可以继续留着。
- 页面「设置」会显示是否检测到；没有就点「怎么安装」，里面有官网和清华镜像。
- 也可以手动指定：`set DOCVAULT_SOFFICE=C:\Program Files\LibreOffice\program\soffice.exe`。
- 转换在本机临时目录进行，结果按版本内容缓存在 `.docvault/preview-cache`，失败自动回落网页预览。

## 接 Gitee（可选）

页面上就能接：第一次打开时选「同时备份到 Gitee」，粘贴私人令牌即可，名字和邮箱会自动读出来。
也可以走命令行（IT 批量部署）：

```bash
set DOCVAULT_TOKEN=私人令牌
docvault init --name "王小明" --email "wxm@example.com" \
  --gitee-user 账号 --prefix docs --used-mb 0
```

- 令牌只做一件事：调 Gitee 的 OpenAPI。读身份（`/user`）、列仓库、建私有仓 `docs-001`。
- 自动创建私有仓 `docs-001`；写到 450 MB 自动封存、建下一个仓，用户无感。
- 令牌用 DPAPI 加密保存在 `.docvault/cred`；`state.json` 与日志里没有明文。
- 换机器用同一个令牌配置，会接上已有仓库，不另起一条链。
- 每次打开自动拉取；两边同时改同一份文件时会拒绝覆盖，提示先 `pull`。

## 需要装什么

**不需要装 git。** 版本历史由 docvault 自己维护——它内嵌了 go-git，直接读写 `.git` 对象，
全程不调用 `git.exe`（`grep exec.Command` 里只有 `explorer` / `rundll32` / LibreOffice）。
也不依赖 .NET、VC++ 运行库、Python：整包就是两个静态 exe。

唯一可选的是 LibreOffice，只影响「高保真预览」，装不装都能存档、回滚。

## 命令一览

| 命令 | 用途 |
|---|---|
| `init` | 初始化工作目录，可选接 Gitee |
| `checkin [--note]` | 存档；省略说明则逐文件生成 |
| `prepare` | 只看会生成什么说明，不写库 |
| `log` | 文件历史 |
| `restore` | 回到某个版本（新提交） |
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
internal/app      分片、容量、版本、归档、锁、可选模型
internal/render   docx/xlsx/pptx → HTML（离线）
internal/mcp      stdio JSON-RPC，可选入口
internal/ui       本机页面
```

## 边界

- 不做 docx 自动合并：二进制无法可靠合并，工具只做对比与登记。
- 不自动安装 LibreOffice：只在检测到已安装时使用，安装引导放在页面「设置」里。
- 不自动安装/改写任何助手的 MCP 配置；不调用任何助手运行时。
- 不做自动存档（cron / 文件监听）。
- 只支持 Windows 10/11 x64 构建；macOS 需要重新编译。

重置后的产品定义见 [docs/PRD-v1.md](docs/PRD-v1.md)。

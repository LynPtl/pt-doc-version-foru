# 文档存档（docvault）

给非技术文员的文档版本控制：**改完 → 说一句「存档」→ 要回滚时说「回到周三那版」**。

没有服务端、没有对象存储、没有数据库。历史存在客户自己的 Gitee 私有仓库里，
本机只有一个 exe。

## 下载使用（不用 clone）

打开 [Releases](https://github.com/LynPtl/pt-doc-version-foru/releases) 下载
`docvault-windows-x64.zip`，解压后双击 **「安装.bat」**。

包里已经带好 exe、安装/卸载脚本和手册：不需要 Go，不需要 git，不需要命令行。
校验包完整性可以对比 Release 里的 `SHA256SUMS.txt`。

只有改代码才需要 clone 这个仓库。

## 它能做什么

| 能力 | 说明 |
|---|---|
| 存档 | 一次可存多个文件；说明自动生成，可改后确认 |
| 历史 | 跨分片仓的一条时间线，能看到时间、谁改的、改了什么 |
| 回滚 | 恢复旧版本并记为新版本，历史永不被改写 |
| 并行稿 | 同事发来的稿子导入成版本线，三方对比后人工合并、双父汇合 |
| 自动切仓 | 单仓 450 MB 自动封存、自动建下一个仓，用户无感 |
| 容量护栏 | 90% 提示归档、95% 拒存，避免撞上远端配额 |
| 归档导出 | 全部分片仓 + 清单 + 校验和，自包含、脱离本程序也能读 |
| 三种入口 | 命令行、agent（MCP）、本机网页 |

## 零配置上手（推荐）

给非技术用户的路径只有三步，配置全由 agent 问出来：

1. 把这一组文件放在同一个文件夹（例如 `D:\tools\`）：

```
docvault.exe      安装.bat      install.ps1
                  卸载.bat      uninstall.ps1
```
2. **双击 `安装.bat`**，回车确认文档文件夹。
   它会自动找到 Pi / Claude Desktop / omp 的 MCP 配置并写入，**原文件先备份**；
   从没配过 MCP 的客户端也会被识别（判据是"装了没有"，不是"有没有配置文件"）。
   装完在 omp 里执行 `/mcp reload`（或重启）；用 `--profile` 的话要装到对应 profile 的目录。
   检测不到助手时，会在 exe 旁边生成 `mcp-config.json`，交给 IT 贴一次即可。
3. 打开（或重启）助手，说：**「帮我配置文档存档」**

agent 会依次问，**接了 Gitee 就只问两个问题**：

| 它会问 | 你的回答 |
|---|---|
| 文档放在哪个文件夹？ | 「就用默认的」或指定一个 |
| 要不要备份到 Gitee？ | 「要」→ 给账号名或私人令牌，名字和邮箱由程序从账号里读，**不再问你** |
| （只有不接 Gitee 时才问）名字和邮箱？ | 名字会出现在每条历史记录里 |

账号里没有公开邮箱时会用 `<账号名>@users.noreply.gitee.com` 作为提交邮箱；
如果用户主动报了名字/邮箱，则优先用用户给的。

配置过程中工作目录还没初始化也没关系：`docvault mcp` 会以「引导模式」启动，
只暴露 `get_started` / `configure` 两个工具，配置完立刻解锁另外 11 个（含「打开存档页面」）。
随时说「现在配置到哪了」可以让 agent 重新读状态；说得不清楚时它会重问，不会替你编名字。

## 想先试一下？

```bash
docvault sandbox
```

生成一个可丢弃的环境（临时工作区 + 本地裸仓库远端），已经预置两版文件和推送记录，
可以直接看历史、开页面、试回滚。不联网、不碰真实账号。详见 [docs/沙箱测试.md](docs/沙箱测试.md)。

> 安装脚本分两层：`安装.bat` 只做启动（纯 ASCII，避免 cmd 的代码页问题），
> 中文界面在 `install.ps1` 里（UTF-8 BOM）。公司禁用 PowerShell 时，直接跑 `docvault install --workspace <目录>`。

## 卸载

双击 **`卸载.bat`**：

1. 从 pi / Claude Desktop / omp 的配置里移除 `docvault`（每个文件先备份，其它 server 不动）
2. 再问一句「是否同时删除版本历史」——选是只删 `.docvault` 目录，**文档一个都不会删**

命令行等价：`docvault uninstall [--dry-run]`。

## 手动配置（IT 用）

```bash
# 只在本机
docvault init --name "王小明" --email "wxm@example.com"

# 接 Gitee
set DOCVAULT_TOKEN=私人令牌
docvault init --name "王小明" --email "wxm@example.com" --gitee-user 账号 --prefix docs --used-mb 0
```

## 快速开始（命令行）

```bash
# 1. 初始化（本地仓库，先不接远端）
docvault init --name "王小明" --email "wxm@example.com"

# 2. 把文档放进工作目录，然后存档
docvault checkin --note "首次存档" 合同.docx

# 3. 看历史
docvault log 合同.docx

# 4. 改了之后，让程序自己写说明
docvault checkin 合同.docx

# 5. 回滚（版本号可只写前 7 位）
docvault restore 合同.docx 1a2b3c4
```

默认工作目录取环境变量 `DOCVAULT_ROOT`，未设置则用当前目录。

## 接 Gitee（SaaS 交付形态）

```bash
export DOCVAULT_TOKEN=你的私人令牌          # 临时用环境变量，不写入加密存储
docvault init --name "王小明" --email "wxm@example.com" \
  --gitee-user 你的账号 --prefix docs --used-mb 0
```

- 自动创建私有仓库 `docs-001`；切仓时自动创建 `docs-002`…
- 账号里已有同名仓库会**直接拒绝**，不会覆盖别人的仓（用 `--prefix` 换个前缀）
- `--used-mb` 登记账号原有占用：Gitee 的 5 GB 是账号级的，API 查不到已用量
- 令牌用 Windows DPAPI 加密保存在 `.docvault\cred`，绑定当前 Windows 用户；`state.json` 与日志里没有明文
- 换用户或换机器时解不开，程序当作没有凭据，会让你重新配置

## 接 agent（MCP）

```bash
docvault config        # 打印可直接粘贴的 mcpServers 片段
```

片段长这样，粘进 WorkBuddy / omp / pi / Claude Desktop 的 MCP 配置即可：

```json
{
  "mcpServers": {
    "docvault": {
      "command": "D:\\path\\to\\docvault.exe",
      "args": ["mcp"],
      "env": { "DOCVAULT_ROOT": "D:\\我的文档" }
    }
  }
}
```

只依赖 `tools/call`，不用 elicitation / sampling / resources，任何 MCP 客户端都能用。
写坏内容的操作（回滚、导入、汇合、导出）需要一次性确认令牌。

握手时还会下发一段 **server instructions**，要求客户端不要在这个目录执行
`git clean` / `git reset --hard` / `git checkout -- .`——工作区是用户的文档目录，
未存档的新文件在 git 看来是"未跟踪"，`git clean -fd` 会直接删掉真实文档。

## 两台电脑用同一份历史

- **第二台电脑**装好后用同一个 Gitee 令牌配置：程序发现账号里已有 `docs-001`，会直接把它拉下来接上，不会另建一条链。
- 每次打开工作区都会**自动拉取**远端新提交（一分钟内只拉一次；离线不影响本地使用）。
- 第二台电脑上文件不在本机时，页面的「已移除」里能逐个恢复。
- **两边同时改了同一份文件**：后推的一方会被拒绝（不会覆盖），提示先 `docvault pull`；拉取时发现两边都有新提交不会自动合并——宁可停下也不生成一份说不清的历史。
  这时点页面上的「以远端为准」（或 `docvault pull --keep-local`）：主线对齐远端，**本地这版会存成一条并行稿**，文件本身不动，之后可以对比、手动合并。

## 本机页面

```bash
docvault ui                # 默认 127.0.0.1:8787，自动打开浏览器（--no-open 关闭）
```

只绑本机并强制带访问密钥。左右两栏可拖动调整宽度（会记住）。页面提供：按目录树排的文件列表（可折叠、可搜索、按最近改动排序）、「已移除」文件的历史找回（分页）、版本时间线
（每版附一句程序算出的「改了什么」）、一键存档、**改说明**（只改显示文字，历史不动）、
**只读预览任意历史版本**（含「下载这一版」「与上一版对比」）、回滚（回滚前自动存下未存档的改动）、
**导入并行稿**、三方对比、**导出合并清单**、**选最终稿合并**。

浏览器拿不到本地路径，所以导入与合并走**文件上传**（上限 64 MB）：点「导入并行稿」
选同事发来的文件，点「合并（选最终稿）」选你合好的稿子，内容由页面传给程序。

扩展名必须与目标文件一致（`.docx` 对 `.docx`）——扩展名不同就是不同文件，程序直接拒绝。

## 预览引擎（可选的高保真）

预览有两种模式，自动选择：

| 模式 | 条件 | 效果 |
|---|---|---|
| 内置 HTML | 默认，零依赖 | 标题、加粗、字号、颜色、对齐、列表、表格、图片、超链接、分页符 |
| LibreOffice → PDF | 检测到 `soffice` 时自动启用 | 真排版：分页、页边距、页眉页脚、图表、SmartArt、精确间距 |

安装（约 350 MB，一次性，**不会自动装**，必须明确同意）：

```bat
安装预览引擎.bat            :: 双击，默认走国内镜像下载安装
docvault office --install   :: 命令行等价（镜像优先，失败自动退回 winget）
docvault office --plan      :: 只看镜像上的版本与下载地址，不下载
docvault office --open      :: 打开官方下载页手动装
docvault office --check     :: 验证是否装好（已装返回 0）
```

**国内网络实测**（同一份 165 MB 的 msi）：

| 来源 | 首字节 | 速度 | 下载耗时 |
|---|---|---|---|
| 清华 TUNA 镜像 | 0.08 s | 4.1 MB/s | ~40 秒 |
| 官方 TDF（winget 用的） | 5.19 s | 575 KB/s | ~5 分钟 |

所以默认先走镜像（清华 → 中科大），都失败才退回 winget；`--winget` 可强制走 winget，
`--mirror` 强制只走镜像。下载完会校验字节数，再交给 `msiexec /passive`（会弹一次管理员确认）。

`安装.bat` 里也会问一句「现在装吗？（约 350MB，可跳过）」，选 N 就继续用内置渲染。

- 指定路径：`set DOCVAULT_SOFFICE=C:\path\to\soffice.com`
- 检测位置：环境变量 → PATH → `C:\Program Files\LibreOffice\program\soffice.com`
- 首次转换约 2–4 秒，结果按内容哈希缓存在 `.docvault\cache\pdf`（上限 512 MB，自动淘汰）
- **全部在本机完成**，不联网、不上传
- 页面里可以随时「看 HTML 版 / 看排版版」切换；PDF 转换失败会自动回落到 HTML

`docvault doctor` 会显示当前用的是哪个引擎。

## 命令一览

| 命令 | 用途 |
|---|---|
| `init` | 初始化工作目录，可选接 Gitee |
| `checkin [--note]` | 存档，省略说明则自动生成 |
| `prepare` | 只看会生成什么说明，不写库 |
| `log` | 文件历史 |
| `restore` | 回到某个版本（新提交） |
| `lines` | 列出版本线 |
| `import` | 导入外部稿为版本线 |
| `compare` | 三方段落对比（只有A改/只有B改/两边都改） |
| `merge` | 用最终稿汇合 |
| `status` | 容量与仓库数 |
| `sync` | 重试推送 |
| `mcp` | stdio MCP 服务 |
| `config` | 打印 MCP 客户端配置 |
| `install` | 自动写入助手的 MCP 配置 |
| `sandbox` | 建一个可丢弃的演练环境 |
| `doctor` | 自检：是否配置、容量、令牌来源 |
| `uninstall` | 从各助手配置移除 docvault（先备份） |
| `ui` | 本机页面 |

## 工作目录结构

```
我的文档/
  合同/ 汇报/ …        ← 用户只看到这些
  .git                 ← 27 字节的指针文件，指向当前分片仓
  .docvault/
    state.json         ← 分片状态、作者、容量基线（不含令牌）
    index.json         ← path → doc_id，丢失可从提交重建
    repos/docs-001/    ← 每个分片仓的完整仓库目录
```

## 为什么不要在这个目录里手跑 git 命令

工作区是**文档目录**，不是代码仓库。虽然它是合法 git 仓库，但：

- 提交后索引会与提交树保持一致，`git status` 正常情况下是**空的**；
- `.docvault/` 已写入 `.git/info/exclude`，不会出现在状态里；
- 但**未存档的新文件是"未跟踪"**，`git clean -fd` 会把它们当垃圾删掉——那是用户的真实文档。

所以：回滚请用 `docvault restore`（或对助手说「恢复 XX 到某版本」），不要用 `git clean` / `git reset --hard`。

（早期版本有个 bug：提交只更新 ref 不更新 index，导致 `git status` 显示"全部文档已删除"。已修复，并在打开旧工作区时自动重建索引。）

## 容量与归档

- 单仓封存阈值 **450 MB = 500 MB 上限 − 50 MB 单文件上限**，保证任何合法文件都放得下
- 5 GB 是**账号总量**（`init --quota-gb` 可改）；到 90% 提示、95% 拒存
- 界面只留两个数：`账号已用 146.4 MB / 5 GB（2.9%）· 当前仓库 7.6 MB / 450 MB`；悬停可看构成（本工具 / 账号里其它文件 / 测量时间）

**账号占用是自动算的**：Gitee 没有容量字段，但 `git/trees?recursive=1` 会给出每个文件的字节数。
程序遍历账号下所有仓库求和，得到"账号里其它文件"的占用，再加上本工具自己的仓库（本地实测）：

```
容量：账号合计 146.4 MB / 5120.0 MB（3%）· 当前仓 docs-001 7.6 MB / 450.0 MB
      其中本工具 7.6 MB，账号里其它文件 138.8 MB（测量于 11-30 19:46）
```

- 自动触发：`init`/配置时测一次；页面或 `storage_status` 发现超过 30 分钟会顺手刷新
- 手动：`docvault usage`（默认联网重测）、`docvault usage --cached`（只看上次）
- 口径是**当前文件内容字节合计**，不含历史版本占用的对象空间，所以老仓库会略偏小
- 极端情况下 `--set-used-mb` 可手工覆盖（比如客户坚持按 Gitee 后台显示的数为准）
- 删除文件**不释放**容量（git 只增不减），这一点在界面上明示
- `export_archive` 导出 `shards/<仓名>/` + `MANIFEST.json` + `SHA256SUMS`，每个仓目录都是完整 git 仓库

## 安全

- 私人令牌默认用 **Windows DPAPI 加密**保存在 `.docvault/cred`：只有当前 Windows 用户能解密，换用户/换机器解不开
- 环境变量 `DOCVAULT_TOKEN` 优先于已保存的凭据；`state.json` 与日志里永远没有令牌
- `docvault uninstall` 可以干净移除所有助手的 MCP 配置（先备份）
- 有测试锁定：令牌出现在状态文件里就算失败
- 身份只写**仓库级** `git config`（`.docvault/repos/<仓名>/config`），**不改你的全局 `.gitconfig`**
- `docvault install` 写配置前先备份，遇到非法 JSON 直接拒绝，不会破坏已有助手配置
- 本机页面绑定 `127.0.0.1` 并校验访问密钥
- 跨进程写锁：多个 agent 同时打开同一工作目录时不会写坏数据

## 开发

构建并同步到运行目录（`%USERPROFILE%\Documents\docvault-tools`，MCP 配置指向这里）：

```bat
deploy.bat
```

然后在你正在用的助手里执行 `/mcp reload`——**MCP 是常驻进程，重新编译不会热替换它**，
不 reload 就还在用旧版本。

```bash
go build -o docvault.exe ./cmd/docvault
go test ./...
go vet ./...
```

真实 Gitee 联调（只在设置了环境变量时运行，默认跳过）：

```bash
DOCVAULT_GITEE_USER=xxx DOCVAULT_GITEE_TOKEN=yyy \
DOCVAULT_GITEE_REPO=https://gitee.com/xxx/probe.git \
go test ./internal/store -run Gitee -v
```

代码结构：

```
internal/msg      提交信息编码（唯一跨机器存在的元数据）
internal/store    go-git：直接构造 blob/tree/commit，不依赖工作区索引
internal/index    path → doc_id，可重建
internal/doc      docx/xlsx/pptx/txt 段落抽取
internal/diff     段落级差异（删+加合并为修改）
internal/note     规则说明 + OpenAI 兼容客户端
internal/remote   Gitee OpenAPI 建仓
internal/app      分片、容量、版本线、归档、锁
internal/render   docx/xlsx/pptx → HTML（离线，不依赖 Office）
internal/mcp      stdio JSON-RPC，12 个工具
internal/ui       本机页面
```

## 已知边界

- 不做在线文档（腾讯文档/WPS 云/飞书）的实时采集
- 不做 docx 自动合并：二进制无法可靠合并，工具只做对比与登记
- 归档只读挂载尚未实现（导出包本身可直接用 git 读取）
- 只支持 Windows 10/11 x64 构建；macOS 需要重新编译

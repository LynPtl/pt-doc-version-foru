# 交接说明（压缩上下文）

> 给下一次讨论用。读完这篇就不用翻之前的对话记录。

## 1. 一句话

给非技术文员的**文档存档**：改完说一句「存档」，历史存进客户自己的 Gitee 私有仓；没有服务端、没有对象存储、没有数据库，本机一个 exe。

## 2. 形态与部署

```
docvault.exe            单文件（约 15 MB），内置：MCP stdio、本地页面、git 操作
安装.bat / install.ps1   写三个助手的 MCP 配置（pi / Claude Desktop / omp），先备份
卸载.bat / uninstall.ps1 移除配置，可选删 .docvault
安装预览引擎.bat          可选装 LibreOffice（镜像优先，约 40 秒）
deploy.bat               构建 + 同步到 %USERPROFILE%\Documents\docvault-tools
```

MCP 配置指向 `docvault-tools\docvault.exe`，`DOCVAULT_ROOT` 指向工作目录。
**MCP 是常驻进程，改完 exe 必须 `/mcp reload` 或重启助手才生效。**

## 3. 已实现（15 个包，64 次提交，11.2k 行 Go，14 个包有测试）

| 能力 | 包 | 备注 |
|---|---|---|
| 提交信息编码（doc_id/path/hash/来源） | `msg` | 唯一跨机器的元数据载体 |
| 底层 git 提交（tree/commit 直写，不走工作区索引） | `store` | 提交后同步索引，`git status` 干净 |
| 分片切仓（450 MB 封存 → 自动建下一个仓） | `app` | 单仓上限 500 MB − 单文件 50 MB = 450 |
| 承接提交（跨仓历史连续） | `app` | `carried_from` |
| 状态丢失自愈（state.json / index 可重建） | `app` `index` | |
| docx/xlsx/pptx 抽段落 | `doc` | zip+XML，零依赖 |
| 段落 diff（增/删/改，LCS） | `diff` | 程序算，模型只负责措辞 |
| 说明生成（规则 / OpenAI 兼容 / agent） | `note` | 见 §5 |
| Gitee 建仓、推送、账号容量测量 | `remote` | 容量靠 `git/trees` 遍历，API 无 size 字段 |
| MCP 服务端（14 个工具） | `mcp` | 握手下发"禁破坏性 git 命令" |
| 本机页面（文件/时间线/预览/回滚/导入合并） | `ui` | 127.0.0.1 + 访问密钥 |
| 预览：内置 HTML / LibreOffice→PDF | `render` | 镜像安装，按内容哈希缓存 |
| 归档导出（bundle 目录 + MANIFEST + 校验和） | `app` | 归档只读挂载**未做** |
| 跨进程写锁 | `app` | `.docvault/lock`，陈旧锁 15 分钟回收 |
| 令牌 DPAPI 加密落盘 | `cred` | 绑定 Windows 用户；env 变量优先 |

## 4. 关键决策（别再重开）

- **git 只当内容仓库**，元数据在提交信息里，不在服务端。
- **仓库 = 纯物理分片**，与业务目录无关；用户看不到"仓库"这个词。
- **一客户一 Gitee 账号一仓库**，账号归客户公司；多人协作不在 v1。
- **令牌必须跨进程**（agent 每次 reload 都是新进程）→ DPAPI 加密存 `.docvault/cred`，不能只放内存。
- **页面不依赖 agent**；agent 拿不到 endpoint/key，所以页面上的"要模型写"的按钮改为**复制指令**给 agent。
- **Gitee 无容量接口** → 账号占用 = 我方仓库本地实测 + 其它仓库 `git/trees` 求和（30 分钟刷新）。
- **不静默安装 LibreOffice**（165 MB，需明确同意）。

## 5. 说明生成的三条路

1. agent 的模型写好，通过 `checkin --note` 传入（质量最好）
2. `DOCVAULT_LLM_BASE/MODEL/KEY` 配置了 → exe 自己调
3. 都没有 → 规则生成（`修改：金额为38万元，另新增1段`）

页面默认走 2/3；要 agent 写就走"让助手存档"复制指令。

## 6. 当前真实状态（本机）

```
工作区   C:\Users\ptlan\Documents\我的文档（2 个 docx，7.6 MB 历史）
远端     Gitee Ptlantern/docs-001（master 已同步）
容量     账号已用 146.4 MB / 5 GB（其它仓库 138.8 MB 自动测得）
令牌     DPAPI 已保存（换机需重配）
预览     LibreOffice 已装（C:\Program Files\LibreOffice\program\soffice.com）
部署     C:\Users\ptlan\Documents\docvault-tools\docvault.exe（与仓库构建同 sha256）
```

## 7. 明确不做 / 已否决

- **改名/新版合并方案：已否决**（"旧路径消失才算改名" + "疑似新版打分提示" 两版都不采纳）。
  结论：文件名即身份，改名就是另一份文件。这是当前已知的产品缺口，新讨论若要动，从零设计。
- 多人协作、审批流、手机端、在线文档实时采集、docx 自动合并。
- 归档包只读挂载（未做，导出包本身可用 git 直接读）。

## 8. 已知坑（踩过的）

1. **`git clean -fd` 会删未存档的真实文档**——握手时已用 instructions 禁止，文档也写了，但拦不住用户手动敲。
2. **deploy 复制会失败**：Windows 不能覆盖运行中的 exe；脚本会先 `taskkill docvault.exe`，失败要明确报错，别吞。
3. **测试别带 `DOCVAULT_TOKEN`**：曾误连真实账号建了仓库；mcp 测试已 `t.Setenv` 清空。
4. **`.bat` 必须纯 ASCII + CRLF**，中文界面放 `.ps1`（UTF-8 BOM）。有测试锁着。
5. **导入/合并一度漏了 `afterWrite()`**，提交只落本地不推送；已修，有回归测试比对远端 HEAD。
6. **页面 JSON 要显式 tag**：`diff.Change`/`Classified` 曾因大写字段名导致前端读到 undefined。

## 9. 继续工作的命令

```bash
go test ./... && go vet ./...        # 15 包，14 个有测试
deploy.bat                            # 构建 + 同步到 docvault-tools + 提醒 reload
docvault sandbox                      # 可丢弃演练环境（临时工作区 + 本地裸远端）
docvault doctor                       # 配置/容量/令牌来源/预览引擎
docvault usage [--cached]             # 账号容量（默认联网重测）
docvault office [--install|--plan]    # 可选预览引擎
```

## 10. 未决问题

1. 改名支持要不要做、怎么做（上一版方案已否决）。
2. 页面"说明太机械"是否用草稿交接（页面准备 → agent 提交）解决。
3. 试点前需要 15 条文员口吻的评测用例，作为"能不能用"的判据。
4. Gitee 令牌已在对话里出现过，**建议轮换**。

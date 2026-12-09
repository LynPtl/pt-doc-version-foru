param([string]$Version = "dev")

# 把可下载的东西打成一个 zip：启动.exe（双击用）+ docvault.exe（命令行）+ 手册。
#
# 本文件请用 UTF-8 with BOM 保存：Windows PowerShell 5.1 没有 BOM 时按 ANSI 读，
# 里面的「启动.exe」就会变成乱码路径。

$ErrorActionPreference = "Stop"
$root = Split-Path -Parent $MyInvocation.MyCommand.Path
Set-Location $root

$dist = Join-Path $root "dist"
if (Test-Path $dist) { Remove-Item $dist -Recurse -Force }
New-Item -ItemType Directory $dist | Out-Null

$env:CGO_ENABLED = "0"
$env:GOOS = "windows"
$env:GOARCH = "amd64"

# 命令行入口：给 IT 用（init / checkin / pull / doctor …）
go build -trimpath -ldflags "-s -w" -o (Join-Path $dist "docvault.exe") ./cmd/docvault
if ($LASTEXITCODE -ne 0) { throw "构建失败（docvault.exe）" }

# 双击入口：GUI 子系统，没有控制台，中文提示走系统对话框，不会有编码问题
go build -trimpath -ldflags "-s -w -H windowsgui" -o (Join-Path $dist "启动.exe") ./cmd/docvault-launch
if ($LASTEXITCODE -ne 0) { throw "构建失败（启动.exe）" }

# Agent/CI 工作区里的文件可能带 Low 完整性标签；低完整性进程加不了托盘图标，
# 也抢不到前台（Shell_NotifyIcon: Access denied）。交付的 exe 显式标成 Medium。
icacls (Join-Path $dist "启动.exe") /setintegritylevel Medium | Out-Null
if ($LASTEXITCODE -ne 0) { throw "设置启动.exe完整性级别失败" }
icacls (Join-Path $dist "docvault.exe") /setintegritylevel Medium | Out-Null
if ($LASTEXITCODE -ne 0) { throw "设置docvault.exe完整性级别失败" }

$files = @("README.md")
foreach ($f in $files) { Copy-Item $f $dist }
Copy-Item "docs\使用手册.md" $dist
Copy-Item "docs\沙箱测试.md" $dist

$readme = @"
文档存档 $Version

第一次用，按这三步：

1. 把这个文件夹整个解压到随便哪里（比如桌面、D:\工具）。
2. 双击「启动.exe」，在弹出的地址对话框点「复制地址」，粘到浏览器打开；然后关掉对话框。
3. 第一次打开时，页面问你存档放哪儿（默认解压目录，会新建「我的文档」子目录），以及两件事：
   - 只在这台电脑上存档：名字和邮箱（已按 Windows 账号预填，直接点「开始使用」）；
   - 想同时备份到 Gitee：粘贴一个私人令牌就行，名字和邮箱会自动读出来。
   之后每改完一份文档，点页面上的「存档」。

默认纯本地，不联网、不调模型。想要更好的说明，在页面「设置」里填一个
OpenAI 兼容端点（云端或本地都行）；不填也能用。

不需要安装 git：版本历史由 docvault 自己维护（用的是内嵌的 git 实现）。
也不需要 .NET / VC++ 运行库，整个工具就是一个 exe。
只有「高保真预览」（Word/Excel/PPT 按原排版显示）需要 LibreOffice，装不装都能用。

相关文件：
  启动.exe     双击这个
  docvault.exe 命令行版本，给 IT 排查/批量部署用（启动.bat 是它的备用入口）
  使用手册.md   文员版说明
  沙箱测试.md   想先空跑一遍看这里

这个文件夹不能删——页面和历史都靠这里的 exe 和 .docvault 目录。
"@
Set-Content -Path (Join-Path $dist "先看我.txt") -Value $readme -Encoding utf8

New-Item -ItemType Directory -Force (Join-Path $dist "assets") | Out-Null
Copy-Item "assets\docvault-256.png" (Join-Path $dist "assets")

$zip = Join-Path $root "docvault-windows-x64.zip"
if (Test-Path $zip) { Remove-Item $zip -Force }
Compress-Archive -Path (Join-Path $dist "*") -DestinationPath $zip -CompressionLevel Optimal

$sha = [System.Security.Cryptography.SHA256]::Create()
$fs = [System.IO.File]::OpenRead($zip)
try { $hash = ([BitConverter]::ToString($sha.ComputeHash($fs)) -replace "-", "").ToLower() }
finally { $fs.Close(); $sha.Dispose() }
"$hash  docvault-windows-x64.zip" | Set-Content (Join-Path $root "SHA256SUMS.txt") -Encoding ascii

Write-Host ""
Write-Host "已生成：$zip"
Write-Host "SHA256：$hash"

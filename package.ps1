param([string]$Version = "dev")

# 把可下载的东西打成一个 zip：exe + 启动脚本 + 手册。

$ErrorActionPreference = "Stop"
$root = Split-Path -Parent $MyInvocation.MyCommand.Path
Set-Location $root

$dist = Join-Path $root "dist"
if (Test-Path $dist) { Remove-Item $dist -Recurse -Force }
New-Item -ItemType Directory $dist | Out-Null

$env:CGO_ENABLED = "0"
$env:GOOS = "windows"
$env:GOARCH = "amd64"
go build -trimpath -ldflags "-s -w" -o (Join-Path $dist "docvault.exe") ./cmd/docvault
if ($LASTEXITCODE -ne 0) { throw "构建失败" }

$files = @("启动.bat", "README.md")
foreach ($f in $files) { Copy-Item $f $dist }
Copy-Item "docs\使用手册.md" $dist
Copy-Item "docs\沙箱测试.md" $dist

$readme = @"
文档存档 $Version

第一次用，按这三步：

1. 把这个文件夹整个解压到随便哪里（比如桌面、D:\工具）。
2. 双击「启动.bat」，浏览器会打开本机页面。
3. 页面里点「存档」；说明可以改，确认后就是新版本。

默认纯本地，不联网、不调模型。想要更好的说明，在页面「设置」里填一个
OpenAI 兼容端点（云端或本地都行）；不填也能用。

要备份到 Gitee 的话，需要一串私人令牌，见《使用手册》开头。

这个文件夹不能删——页面和历史都靠这里的 docvault.exe。
"@
Set-Content -Path (Join-Path $dist "先看我.txt") -Value $readme -Encoding utf8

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

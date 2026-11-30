param([string]$Version = "dev")

# 把可下载的东西打成一个 zip：exe + 安装/卸载脚本 + 手册。
# 和 CI 里跑的是同一份，本地也能出一样的包。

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

$files = @("安装.bat", "install.ps1", "卸载.bat", "uninstall.ps1", "安装预览引擎.bat", "README.md")
foreach ($f in $files) { Copy-Item $f $dist }
Copy-Item "docs\使用手册.md" $dist
Copy-Item "docs\沙箱测试.md" $dist

$readme = @"
文档存档 $Version

第一次用，按这三步：

1. 把这个文件夹整个解压到随便哪里（比如桌面、D:\工具）。
2. 双击「安装.bat」，按提示回车。它只写配置文件，不改你的文档。
3. 打开（或重启）助手，说一句：帮我配置文档存档。

要备份到 Gitee 的话，需要公司管理员先给一串令牌，见《使用手册》开头。

卸载：双击「卸载.bat」，会先问你，再删配置。

这个文件夹不能删——助手是通过这里的 docvault.exe 干活的。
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

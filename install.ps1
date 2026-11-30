param([switch]$DryRun, [string]$Workspace)

$ErrorActionPreference = "Stop"
$here = Split-Path -Parent $MyInvocation.MyCommand.Path
$exe  = Join-Path $here "docvault.exe"

Write-Host ""
Write-Host "  文档存档 - 安装"
Write-Host "  -------------------------"

if (-not (Test-Path $exe)) {
    Write-Host "  找不到 docvault.exe，请把它和这个脚本放在同一个文件夹。" -ForegroundColor Red
    Read-Host "  按回车退出"
    exit 1
}

$default = Join-Path $env:USERPROFILE "Documents\我的文档"
if ($Workspace) {
    $ws = $Workspace
} elseif ($DryRun) {
    $ws = $default
} else {
    $input = Read-Host "  文档放在哪个文件夹？（直接回车用默认：$default）"
    $ws = if ([string]::IsNullOrWhiteSpace($input)) { $default } else { $input.Trim('"') }
}

if (-not (Test-Path $ws)) {
    New-Item -ItemType Directory -Path $ws -Force | Out-Null
}

Write-Host ""
$cliArgs = @("install", "--workspace", $ws)
if ($DryRun) { $cliArgs += "--dry-run" }
& $exe @cliArgs

Write-Host ""
& $exe office --check *> $null
if ($LASTEXITCODE -ne 0) {
    Write-Host "  提示：装 LibreOffice 后，历史版本的预览会接近原稿（分页、页眉页脚、图表）。"
    if (-not $DryRun) {
        $office = Read-Host "  现在装吗？（约 350MB，可跳过）(y/N)"
        if ($office -match '^(y|Y|是|yes|Yes)$') {
            & $exe office --install
        }
    }
}

Write-Host ""
if ($DryRun) {
    Write-Host "  这是预演，没有改动任何文件。"
} else {
    Write-Host "  接下来：打开（或重启）助手，说「帮我配置文档存档」。"
}
Write-Host ""
if (-not $DryRun) { Read-Host "  按回车退出" }

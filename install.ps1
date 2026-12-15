# mihomo-web-panel 一键安装（Windows 10/11，PowerShell 5.1+）。
#
#   powershell -ExecutionPolicy Bypass -File .\install.ps1
#
#   -Version <v>      指定版本标签（如 v2.0.0），默认 latest
#   -Mirror <prefix>  GitHub 下载加速前缀（如 https://gh-proxy.com/）
#   -Prefix <dir>     安装目录，默认 %LOCALAPPDATA%\mihomo-web-panel
#   -Config <path>    传给 init 的 panel.yaml 路径
#   -FromSource       从当前源码仓库本地构建（需要 Go 1.22+ 与 Node.js 18+）
#   -NoInit           跳过环境探测与 panel.yaml 生成
#   -NoService        只安装二进制，不注册计划任务
param(
    [string]$Version = "latest",
    [string]$Mirror = $env:MIHOMO_WEB_PANEL_MIRROR,
    [string]$Prefix = (Join-Path $env:LOCALAPPDATA "mihomo-web-panel"),
    [string]$Config = "",
    [switch]$FromSource,
    [switch]$NoInit,
    [switch]$NoService
)

$ErrorActionPreference = "Stop"
$Repo = "connectedGraph/mihomo-web-panel"
$BinDir = Join-Path $Prefix "bin"
$Bin = Join-Path $BinDir "mihomo-panel.exe"

function Say([string]$msg) { Write-Host "==> $msg" -ForegroundColor Cyan }
function Warn([string]$msg) { Write-Host "!! $msg" -ForegroundColor Yellow }
function Fail([string]$msg) { Write-Host "错误：$msg" -ForegroundColor Red; exit 1 }

$arch = [System.Runtime.InteropServices.RuntimeInformation]::OSArchitecture
if ($arch -ne [System.Runtime.InteropServices.Architecture]::X64) {
    Fail "当前仅发布 windows/amd64 产物（检测到 $arch）"
}

New-Item -ItemType Directory -Force -Path $BinDir | Out-Null

if ($FromSource) {
    Say "本地源码构建（前端 + Go 单二进制）"
    $Src = Split-Path -Parent $MyInvocation.MyCommand.Path
    if (-not (Test-Path (Join-Path $Src "go.mod"))) { Fail "-FromSource 需要在仓库根目录执行" }
    if (-not (Get-Command go -ErrorAction SilentlyContinue)) { Fail "缺少 Go 1.22+" }
    if (-not (Get-Command npm -ErrorAction SilentlyContinue)) { Fail "缺少 Node.js 18+" }
    Push-Location (Join-Path $Src "web")
    try {
        npm ci --no-audit --no-fund
        if ($LASTEXITCODE -ne 0) { throw "npm ci 失败" }
        npm run build
        if ($LASTEXITCODE -ne 0) { throw "npm run build 失败" }
    } finally { Pop-Location }
    Push-Location $Src
    try {
        $env:CGO_ENABLED = "0"
        go build -trimpath -ldflags "-s -w" -o $Bin ./cmd/mihomo-panel
        if ($LASTEXITCODE -ne 0) { throw "go build 失败" }
    } finally { Pop-Location }
} else {
    $asset = "mihomo-panel_windows_amd64.zip"
    if ($Version -eq "latest") {
        $url = "https://github.com/$Repo/releases/latest/download/$asset"
    } else {
        $url = "https://github.com/$Repo/releases/download/$Version/$asset"
    }
    if ($Mirror) { $url = "$($Mirror.TrimEnd('/'))/$url" }
    Say "下载 $asset（$Version）"
    Write-Host "    $url"
    $tmp = Join-Path $env:TEMP ("mwp-" + [guid]::NewGuid().ToString("N"))
    New-Item -ItemType Directory -Force -Path $tmp | Out-Null
    try {
        $zip = Join-Path $tmp $asset
        try {
            Invoke-WebRequest -Uri $url -OutFile $zip -UseBasicParsing
        } catch {
            Fail "下载失败：$($_.Exception.Message)。可加 -Mirror https://gh-proxy.com/ 或指定 -Version。"
        }
        Expand-Archive -Path $zip -DestinationPath $tmp -Force
        $found = Get-ChildItem -Path $tmp -Recurse -Filter "mihomo-panel.exe" | Select-Object -First 1
        if (-not $found) { Fail "压缩包中没有找到 mihomo-panel.exe" }
        Copy-Item $found.FullName $Bin -Force
    } finally {
        Remove-Item -Recurse -Force $tmp -ErrorAction SilentlyContinue
    }
}

& $Bin version

# 把安装目录加入用户 PATH（幂等）
$userPath = [Environment]::GetEnvironmentVariable("Path", "User")
if (-not $userPath) { $userPath = "" }
if (($userPath -split ";") -notcontains $BinDir) {
    $newPath = (($userPath.TrimEnd(";")) + ";" + $BinDir).TrimStart(";")
    [Environment]::SetEnvironmentVariable("Path", $newPath, "User")
    $env:Path = $env:Path + ";" + $BinDir
    Say "已将 $BinDir 加入用户 PATH（新终端生效）"
}

if (-not $NoInit) {
    Say "探测现有 mihomo 环境并生成 panel.yaml"
    $initArgs = @("init", "--yes")
    if ($Config) { $initArgs += @("--config", $Config) }
    & $Bin @initArgs
    if ($LASTEXITCODE -ne 0) { Warn "init 返回非零状态" }
}

if (-not $NoService) {
    Say "注册登录自启计划任务"
    $svcArgs = @("service", "install")
    if ($Config) { $svcArgs += @("--config", $Config) }
    & $Bin @svcArgs
    if ($LASTEXITCODE -ne 0) { Warn "service install 返回非零状态" }
    & $Bin service status
}

Write-Host ""
Write-Host "安装完成。浏览器打开 http://127.0.0.1:9091/"
Write-Host "内核 mihomo.exe 仍需以管理员身份运行（TUN 需要管理员权限）。"
Write-Host "常用命令：mihomo-panel service status | mihomo-panel init --dry-run | mihomo-panel apply --dry-run"

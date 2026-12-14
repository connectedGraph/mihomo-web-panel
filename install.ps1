# 安装 mihomo-web-panel（Windows 10/11）。
#
#   .\install.ps1                  构建前端 + 初始化配置 + 注册计划任务
#   .\install.ps1 -WithWebUI       额外下载官方 WebUI（MetaCubeXD）静态包
#   .\install.ps1 -SkipFrontend    前端已有 web\dist，跳过 npm 构建
#   .\install.ps1 -NoService       只放文件，不注册计划任务
#
# 需要：Python 3.8+（务必勾选 Add to PATH）；构建前端需要 Node.js 18+。
# 计划任务用 pythonw 隐藏窗口，登录后自动启动面板与守护。
# 说明：Windows 下 mihomo 的 TUN 需要**管理员**权限运行内核本体，
#       面板只通过 external-controller 操作它，本身不需要管理员。

param(
    [switch]$WithWebUI,
    [switch]$SkipFrontend,
    [switch]$NoService
)

$ErrorActionPreference = "Stop"
$Src = Split-Path -Parent $MyInvocation.MyCommand.Path
$ConfigDir = Join-Path $env:APPDATA "mihomo"
$TaskPrefix = "mihomo-web-panel"

function Say([string]$msg) { Write-Host "==> $msg" -ForegroundColor Cyan }
function Warn([string]$msg) { Write-Host "!! $msg" -ForegroundColor Yellow }

# ---------------------------------------------------------------- 依赖检查
Say "检查依赖"

function Find-Python {
    foreach ($cmd in @("python", "py")) {
        $p = Get-Command $cmd -ErrorAction SilentlyContinue
        if ($p) {
            $pyArgs = if ($cmd -eq "py") { @("-3", "-c", "import sys;print(sys.executable)") }
                      else { @("-c", "import sys;print(sys.executable)") }
            try {
                $exe = & $p.Source @pyArgs 2>$null
                if ($exe -and (Test-Path $exe)) { return $exe }
            } catch { }
        }
    }
    return $null
}

$PythonExe = Find-Python
if (-not $PythonExe) {
    throw "未找到 Python。请安装 Python 3.8+ 并勾选 Add python.exe to PATH：https://www.python.org/downloads/windows/"
}
$Pythonw = Join-Path (Split-Path -Parent $PythonExe) "pythonw.exe"
if (-not (Test-Path $Pythonw)) { $Pythonw = $PythonExe }
Write-Host "    python: $PythonExe"

$NodeOk = $false
if (Get-Command node -ErrorAction SilentlyContinue) {
    Write-Host "    node $(node -v) / npm $(npm -v)"
    $NodeOk = $true
}
if (-not (Test-Path (Join-Path $Src "web\dist\index.html")) -and -not $SkipFrontend) {
    if (-not $NodeOk) {
        throw "缺少 Node.js 18+，无法构建前端。安装后重跑，或使用 -SkipFrontend（需已有 web\dist）。"
    }
}

if (-not (Get-Command mihomo.exe -ErrorAction SilentlyContinue)) {
    if (-not (Get-Command mihomo -ErrorAction SilentlyContinue)) {
        Warn "PATH 里没有 mihomo 内核。面板可运行，但没有内核就没有节点与流量。"
        Warn "下载：https://github.com/MetaCubeX/mihomo/releases（选 windows-amd64，改名为 mihomo.exe 放进 PATH）"
    }
}

# ---------------------------------------------------------------- 配置
Say "初始化配置（已存在则保留）"
New-Item -ItemType Directory -Force -Path $ConfigDir | Out-Null
$cfgFile = Join-Path $Src "etc\config.py"
if (-not (Test-Path $cfgFile)) {
    Copy-Item (Join-Path $Src "etc\config.example.py") $cfgFile
    Write-Host "    已生成 etc\config.py（订阅地址、端口、规则预设都在这里改）"
} else {
    Write-Host "    etc\config.py 已存在，保留"
}
$guardDst = Join-Path $ConfigDir "guard.conf"
if (-not (Test-Path $guardDst)) {
    Copy-Item (Join-Path $Src "etc\guard.conf.example") $guardDst
    Write-Host "    已写入 $guardDst"
}
$appsDst = Join-Path $ConfigDir "app-proxy.list"
if (-not (Test-Path $appsDst)) {
    # 初始清单取平台默认进程名（Windows 用 exe 名）
    $seed = @'
import sys
sys.path.insert(0, sys.argv[1])
import panelconfig
print("# 由 mihomo 面板维护：每行一个进程名；前缀 ! 表示强制直连")
for name in panelconfig.cfg()["DEFAULT_APPS"]:
    print(name)
'@
    $seedFile = Join-Path $env:TEMP "mwp-seed.py"
    Set-Content -Path $seedFile -Value $seed -Encoding UTF8
    & $PythonExe $seedFile (Join-Path $Src "lib") | Set-Content -Path $appsDst -Encoding UTF8
    Remove-Item -Force $seedFile
    Write-Host "    已写入 $appsDst"
}
$pref = Join-Path $ConfigDir "preferred-nodes.txt"
if (-not (Test-Path $pref)) { New-Item -ItemType File -Path $pref | Out-Null }
Write-Host "    mihomo 工作目录：$ConfigDir"

# ---------------------------------------------------------------- 前端
if (-not $SkipFrontend) {
    Say "构建分流面板前端（web\：React + TypeScript）"
    Push-Location (Join-Path $Src "web")
    try {
        npm install --no-audit --no-fund
        if ($LASTEXITCODE -ne 0) { throw "npm install 失败" }
        npm run build
        if ($LASTEXITCODE -ne 0) { throw "npm run build 失败" }
    } finally {
        Pop-Location
    }
} else {
    if (-not (Test-Path (Join-Path $Src "web\dist\index.html"))) {
        Warn "web\dist 不存在，面板首页只会显示「还没构建」"
    }
}

# ---------------------------------------------------------------- 官方 WebUI
Say "官方 WebUI（MetaCubeXD）"
$webuiDist = Join-Path $Src "webui\dist\index.html"
if ($WithWebUI -or -not (Test-Path $webuiDist)) {
    if ($WithWebUI) {
        try {
            $tgz = Join-Path $env:TEMP "metacubexd.tgz"
            $url = "https://github.com/MetaCubeX/metacubexd/releases/latest/download/compressed-dist.tgz"
            Invoke-WebRequest -Uri $url -OutFile $tgz -UseBasicParsing
            $dest = Join-Path $Src "webui\dist"
            Remove-Item -Recurse -Force $dest -ErrorAction SilentlyContinue
            New-Item -ItemType Directory -Force -Path $dest | Out-Null
            tar -xzf $tgz -C $dest
            if ($LASTEXITCODE -ne 0) { throw "解压失败（需要 Windows 10 1803+ 自带的 tar）" }
            Remove-Item -Force $tgz
            Write-Host "    已下载 MetaCubeXD"
        } catch {
            Warn "MetaCubeXD 下载失败：$($_.Exception.Message)"
        }
    }
}
if (Test-Path $webuiDist) {
    Copy-Item (Join-Path $Src "webui\config.js") (Join-Path $Src "webui\dist\config.js") -Force
    # 内核的 external-ui: ui 是相对 -d 工作目录的路径，这里用目录联接指向静态包
    $uiLink = Join-Path $ConfigDir "ui"
    Remove-Item -Force -Recurse $uiLink -ErrorAction SilentlyContinue
    try {
        New-Item -ItemType Junction -Path $uiLink -Target (Join-Path $Src "webui\dist") | Out-Null
        Write-Host "    已联接 $uiLink -> $Src\webui\dist"
    } catch {
        Copy-Item -Recurse -Force (Join-Path $Src "webui\dist") $uiLink
        Write-Host "    已复制静态包到 $uiLink"
    }
} else {
    Warn "缺少 webui\dist，官方 WebUI 入口不可用（可重跑 .\install.ps1 -WithWebUI）"
}

# ---------------------------------------------------------------- 桌面快捷方式
Say "创建桌面快捷方式（浏览器书签见 README）"
$desktop = [Environment]::GetFolderPath("Desktop")
$links = @{
    "mihomo 控制台.url" = "http://127.0.0.1:9091/"
    "mihomo 官方WebUI.url" = "http://127.0.0.1:9090/ui/"
    "mihomo 兜底WebUI.url" = "http://127.0.0.1:9092/"
}
foreach ($name in $links.Keys) {
    $path = Join-Path $desktop $name
    "[InternetShortcut]`r`nURL=$($links[$name])`r`n" | Set-Content -Path $path -Encoding ASCII
}
Write-Host "    已写入 3 个 .url 到桌面（可直接拖进浏览器书签栏）"

# ---------------------------------------------------------------- 计划任务
if (-not $NoService) {
    Say "注册计划任务（登录自启 / 每日更新）"
    $tasks = @(
        @{ Name = "$TaskPrefix-panel"; Cmd = "`"$Pythonw`" `"$Src\bin\mihomo-panel`""; Sched = "ONLOGON" },
        @{ Name = "$TaskPrefix-guard"; Cmd = "`"$Pythonw`" `"$Src\bin\mihomo-guard`""; Sched = "ONLOGON" },
        @{ Name = "$TaskPrefix-webui"; Cmd = "`"$Pythonw`" `"$Src\bin\mihomo-webui`""; Sched = "ONLOGON" },
        @{ Name = "$TaskPrefix-update"; Cmd = "`"$PythonExe`" `"$Src\bin\mihomo-update`""; Sched = "DAILY" }
    )
    foreach ($t in $tasks) {
        if ($t.Name -eq "$TaskPrefix-webui" -and -not (Test-Path $webuiDist)) { continue }
        $extra = if ($t.Sched -eq "DAILY") { @("/ST", "05:30") } else { @() }
        & schtasks /Create /F /TN $t.Name /TR $t.Cmd /SC $t.Sched @extra | Out-Null
        if ($LASTEXITCODE -ne 0) { Warn "计划任务 $($t.Name) 注册失败" }
    }
    & schtasks /Run /TN "$TaskPrefix-panel" | Out-Null
    & schtasks /Run /TN "$TaskPrefix-guard" | Out-Null
    if (Test-Path $webuiDist) { & schtasks /Run /TN "$TaskPrefix-webui" | Out-Null }
    Start-Sleep -Seconds 2
}

Say "把本地定制注入当前配置"
try {
    & $PythonExe (Join-Path $Src "bin\mihomo-apply-apps")
} catch {
    Warn "注入失败（内核未运行时可忽略，启动内核后再执行一次）"
}

Write-Host @"

安装完成，浏览器打开（建议三个都收藏）：

  分流面板        http://127.0.0.1:9091/
  官方 WebUI      http://127.0.0.1:9090/ui/
  兜底 UI         http://127.0.0.1:9092/

计划任务：schtasks /Query /TN mihomo-web-panel-panel
下一步：
  1. 编辑 $cfgFile 填 SUB_URL（订阅地址）
  2. 以管理员身份运行 mihomo 内核（TUN 需要管理员），例如：
       mihomo.exe -d "$ConfigDir"
     想开机自启可以用 NSSM 装成服务：
       nssm install mihomo "C:\path\to\mihomo.exe" -d "$ConfigDir"
  3. 打开面板勾选要分流/直连的进程，点「应用并热重载」
"@

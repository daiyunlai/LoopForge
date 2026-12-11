# Author: DaiYunLai
# Created: 2026-12-10 22:15:00 +08:00
# Description: Windows 原生执行机器（CLI Runner）一键接入、服务常驻、升级与卸载 PowerShell 脚本。

param(
  [string]$Server = "",
  [string]$Token = "",
  [string]$Name = "",
  [int]$Concurrency = 1,
  [string]$Workspace = "",
  [string]$BinDir = "",
  [string]$From = "",
  [string]$DownloadUrl = "",
  [string]$Source = "",
  [switch]$Service,
  [switch]$NoStart,
  [switch]$NoAutoUpdate,
  [switch]$Upgrade,
  [switch]$Uninstall,
  [switch]$Pool
)

Set-StrictMode -Version Latest
$ErrorActionPreference = "Stop"

try {
  [Net.ServicePointManager]::SecurityProtocol = [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12
} catch {}

function Write-BindInfo {
  param([string]$Message)
  Write-Host "[bind-cli] $Message"
}

function Write-BindWarn {
  param([string]$Message)
  Write-Warning "[bind-cli] $Message"
}

function Exit-BindFail {
  param([string]$Message)
  [Console]::Error.WriteLine("[bind-cli] 错误: $Message")
  exit 1
}

function Get-RunnerArch {
  $arch = $env:PROCESSOR_ARCHITEW6432
  if ([string]::IsNullOrWhiteSpace($arch)) {
    $arch = $env:PROCESSOR_ARCHITECTURE
  }
  switch ($arch.ToUpperInvariant()) {
    "AMD64" { return "amd64" }
    "X64"   { return "amd64" }
    "ARM64" { return "arm64" }
    default { Exit-BindFail "不支持的架构: $arch" }
  }
}

function Test-WindowsAbsolutePath {
  param([string]$PathValue)
  if ([string]::IsNullOrWhiteSpace($PathValue)) {
    return $false
  }
  if ($PathValue -match '[\x00-\x1f\x7f]') {
    return $false
  }
  if ($PathValue -match '^[a-zA-Z]:[\\/]') {
    return $true
  }
  if ($PathValue -match '^\\\\[^\\/?*"<>|]+\\[^\\/?*"<>|]+') {
    return $true
  }
  return $false
}

function Test-PEBinary {
  param([string]$PathValue)
  if (-not (Test-Path -LiteralPath $PathValue -PathType Leaf)) {
    return $false
  }
  $fs = $null
  try {
    $fs = [System.IO.File]::OpenRead($PathValue)
    if ($fs.Length -lt 64) {
      return $false
    }
    $buf = New-Object byte[] 2
    $read = $fs.Read($buf, 0, 2)
    return ($read -eq 2 -and $buf[0] -eq 0x4D -and $buf[1] -eq 0x5A)
  } catch {
    return $false
  } finally {
    if ($fs) { $fs.Dispose() }
  }
}

function Test-ELFBinary {
  param([string]$PathValue)
  if (-not (Test-Path -LiteralPath $PathValue -PathType Leaf)) {
    return $false
  }
  $fs = $null
  try {
    $fs = [System.IO.File]::OpenRead($PathValue)
    if ($fs.Length -lt 64) {
      return $false
    }
    $buf = New-Object byte[] 4
    $read = $fs.Read($buf, 0, 4)
    return ($read -eq 4 -and $buf[0] -eq 0x7F -and $buf[1] -eq 0x45 -and $buf[2] -eq 0x4C -and $buf[3] -eq 0x46)
  } catch {
    return $false
  } finally {
    if ($fs) { $fs.Dispose() }
  }
}

function Write-Utf8NoBomFile {
  param([string]$PathValue, [string]$Content)
  $parent = Split-Path -Parent $PathValue
  if ($parent -and -not (Test-Path -LiteralPath $parent)) {
    New-Item -ItemType Directory -Path $parent -Force | Out-Null
  }
  $utf8NoBom = New-Object System.Text.UTF8Encoding($false)
  [System.IO.File]::WriteAllText($PathValue, $Content, $utf8NoBom)
}

function Write-Utf8BomFile {
  param([string]$PathValue, [string]$Content)
  $parent = Split-Path -Parent $PathValue
  if ($parent -and -not (Test-Path -LiteralPath $parent)) {
    New-Item -ItemType Directory -Path $parent -Force | Out-Null
  }
  $utf8Bom = New-Object System.Text.UTF8Encoding($true)
  [System.IO.File]::WriteAllText($PathValue, $Content, $utf8Bom)
}

function Protect-PrivateFile {
  param([string]$PathValue)
  $account = $env:USERNAME
  if ([string]::IsNullOrWhiteSpace($account)) {
    try { $account = [System.Security.Principal.WindowsIdentity]::GetCurrent().Name } catch { $account = "" }
  }
  if ([string]::IsNullOrWhiteSpace($account)) {
    return
  }
  try {
    $null = & icacls $PathValue /inheritance:r /grant:r "${account}:(F)" 2>$null
  } catch {}
}

function Add-WindowsCLISearchPaths {
  $candidates = New-Object System.Collections.Generic.List[string]
  if ($env:APPDATA) { $candidates.Add((Join-Path $env:APPDATA "npm")) }
  if ($env:LOCALAPPDATA) { $candidates.Add((Join-Path $env:LOCALAPPDATA "Microsoft\WinGet\Links")) }
  if ($env:NVM_SYMLINK) { $candidates.Add($env:NVM_SYMLINK) }
  if ($UserHome) {
    $candidates.Add((Join-Path $UserHome "AppData\Roaming\npm"))
    $candidates.Add((Join-Path $UserHome ".nvmd\bin"))
    $candidates.Add((Join-Path $UserHome ".local\bin"))
    $candidates.Add((Join-Path $UserHome "scoop\shims"))
  }
  $existing = @()
  if ($env:PATH) {
    $existing = $env:PATH -split ';'
  }
  foreach ($dir in $candidates) {
    if ([string]::IsNullOrWhiteSpace($dir)) { continue }
    if ((Test-Path -LiteralPath $dir -PathType Container) -and ($existing -notcontains $dir)) {
      $env:PATH = "$dir;$env:PATH"
      $existing = $env:PATH -split ';'
    }
  }
}

function Find-HostChromium {
  foreach ($name in @("chrome", "msedge", "chromium", "chromium-browser", "google-chrome")) {
    $cmd = Get-Command $name -ErrorAction SilentlyContinue | Select-Object -First 1
    if ($cmd -and $cmd.Source) {
      return $cmd.Source
    }
  }
  $roots = @($env:ProgramFiles, ${env:ProgramFiles(x86)}, $env:LOCALAPPDATA)
  foreach ($root in $roots) {
    if ([string]::IsNullOrWhiteSpace($root)) { continue }
    foreach ($rel in @("Google\Chrome\Application\chrome.exe", "Chromium\Application\chrome.exe", "Microsoft\Edge\Application\msedge.exe")) {
      $p = Join-Path $root $rel
      if (Test-Path -LiteralPath $p -PathType Leaf) { return $p }
    }
  }
  $pwRoots = @()
  if ($env:LOCALAPPDATA) { $pwRoots += (Join-Path $env:LOCALAPPDATA "ms-playwright") }
  if ($UserHome) { $pwRoots += (Join-Path $UserHome "AppData\Local\ms-playwright") }
  foreach ($pwRoot in $pwRoots) {
    if (Test-Path -LiteralPath $pwRoot -PathType Container) {
      $match = Get-ChildItem -Path $pwRoot -Filter "chrome.exe" -Recurse -ErrorAction SilentlyContinue | Select-Object -First 1
      if ($match) { return $match.FullName }
    }
  }
  return $null
}

function Read-EnvValue {
  param([string]$PathValue, [string]$Key)
  if (-not (Test-Path -LiteralPath $PathValue -PathType Leaf)) {
    return ""
  }
  foreach ($line in (Get-Content -LiteralPath $PathValue -ErrorAction SilentlyContinue)) {
    if ($line -match "^\s*$([regex]::Escape($Key))=(.*)$") {
      return $Matches[1].Trim().Trim('"').Trim("'")
    }
  }
  return ""
}

function Stop-RunnerProcesses {
  try {
    $procs = Get-CimInstance Win32_Process -ErrorAction SilentlyContinue
    foreach ($p in $procs) {
      if ($p.ProcessId -eq $PID) { continue }
      $cmdLine = [string]$p.CommandLine
      $exePath = [string]$p.ExecutablePath
      $matchWrapper = ($cmdLine -and $cmdLine.IndexOf($BackgroundScript, [System.StringComparison]::OrdinalIgnoreCase) -ge 0)
      $matchBinary = ($exePath -and $exePath.Equals($Binary, [System.StringComparison]::OrdinalIgnoreCase)) -or
                     ($cmdLine -and $cmdLine.IndexOf($Binary, [System.StringComparison]::OrdinalIgnoreCase) -ge 0)
      if ($matchWrapper -or $matchBinary) {
        Stop-Process -Id $p.ProcessId -Force -ErrorAction SilentlyContinue
      }
    }
  } catch {}
  if (Test-Path -LiteralPath $BackgroundPid -PathType Leaf) {
    $pidText = (Get-Content -LiteralPath $BackgroundPid -Raw -ErrorAction SilentlyContinue)
    if ($pidText -and ($pidText.Trim() -match '^\d+$')) {
      Stop-Process -Id ([int]$pidText.Trim()) -Force -ErrorAction SilentlyContinue
    }
    Remove-Item -LiteralPath $BackgroundPid -Force -ErrorAction SilentlyContinue
  }
}

function Get-HeadlessPowerShellSpec {
  param([string]$ScriptPath)
  $conhostExe = Join-Path $env:SystemRoot "System32\conhost.exe"
  if (-not (Test-Path -LiteralPath $conhostExe -PathType Leaf)) {
    $conhostExe = "conhost.exe"
  }
  $psExe = Join-Path $env:SystemRoot "System32\WindowsPowerShell\v1.0\powershell.exe"
  if (-not (Test-Path -LiteralPath $psExe -PathType Leaf)) {
    $psExe = "powershell.exe"
  }
  return @{
    Conhost = $conhostExe
    PowerShell = $psExe
    TaskArgument = "--headless `"$psExe`" -NoProfile -ExecutionPolicy Bypass -WindowStyle Hidden -File `"$ScriptPath`""
    ProcessArgumentList = @("--headless", $psExe, "-NoProfile", "-ExecutionPolicy", "Bypass", "-WindowStyle", "Hidden", "-File", $ScriptPath)
    RunKeyCommand = "`"$conhostExe`" --headless `"$psExe`" -NoProfile -ExecutionPolicy Bypass -WindowStyle Hidden -File `"$ScriptPath`""
  }
}

function New-RunnerScheduledTaskSettings {
  return New-ScheduledTaskSettingsSet -AllowStartIfOnBatteries -DontStopIfGoingOnBatteries -StartWhenAvailable -ExecutionTimeLimit ([TimeSpan]::Zero) -MultipleInstances IgnoreNew -RestartCount 999 -RestartInterval (New-TimeSpan -Minutes 1)
}

function Remove-RunnerScheduledTask {
  if (-not (Get-Command Get-ScheduledTask -ErrorAction SilentlyContinue)) {
    return $false
  }
  $task = Get-ScheduledTask -TaskName $TaskName -ErrorAction SilentlyContinue
  if ($task) {
    Stop-ScheduledTask -TaskName $TaskName -ErrorAction SilentlyContinue
    Unregister-ScheduledTask -TaskName $TaskName -Confirm:$false -ErrorAction SilentlyContinue
    return $true
  }
  return $false
}

function Remove-RunnerRegistryAutostart {
  $runKey = "HKCU:\Software\Microsoft\Windows\CurrentVersion\Run"
  if (Test-Path -LiteralPath $runKey) {
    try {
      $prop = Get-ItemProperty -Path $runKey -Name $TaskName -ErrorAction SilentlyContinue
      if ($null -ne $prop) {
        Remove-ItemProperty -Path $runKey -Name $TaskName -ErrorAction SilentlyContinue
        return $true
      }
    } catch {}
  }
  return $false
}

function Publish-BinaryFile {
  param([string]$TempPath, [string]$TargetPath)
  if (-not (Test-Path -LiteralPath $TempPath -PathType Leaf) -or ((Get-Item -LiteralPath $TempPath).Length -eq 0)) {
    Exit-BindFail "下载或构建的二进制为空: $TargetPath"
  }
  $dir = Split-Path -Parent $TargetPath
  if ($dir -and -not (Test-Path -LiteralPath $dir)) {
    New-Item -ItemType Directory -Path $dir -Force | Out-Null
  }
  if (Test-Path -LiteralPath $TargetPath -PathType Leaf) {
    $backup = "$TargetPath.old.$(Get-Date -Format 'yyyyMMddHHmmss').$PID"
    try {
      Move-Item -LiteralPath $TargetPath -Destination $backup -Force
      Move-Item -LiteralPath $TempPath -Destination $TargetPath -Force
      Remove-Item -LiteralPath $backup -Force -ErrorAction SilentlyContinue
      return
    } catch {
      if (-not (Test-Path -LiteralPath $TargetPath) -and (Test-Path -LiteralPath $backup)) {
        Move-Item -LiteralPath $backup -Destination $TargetPath -Force -ErrorAction SilentlyContinue
      }
      throw
    }
  }
  Move-Item -LiteralPath $TempPath -Destination $TargetPath -Force
}

function Invoke-DownloadFile {
  param([string]$Url, [string]$OutFile)
  try {
    Invoke-WebRequest -Uri $Url -OutFile $OutFile -UseBasicParsing -ErrorAction Stop
    return ((Test-Path -LiteralPath $OutFile -PathType Leaf) -and ((Get-Item -LiteralPath $OutFile).Length -gt 0))
  } catch {
    return $false
  }
}

function Build-RunnerFromSource {
  param([string]$TargetOS, [string]$SourceRoot, [string]$CommandName, [string]$OutFile)
  if (-not (Get-Command go -ErrorAction SilentlyContinue)) {
    return $false
  }
  $pkgDir = Join-Path $SourceRoot "cmd\$CommandName"
  if (-not (Test-Path -LiteralPath $pkgDir -PathType Container)) {
    return $false
  }
  Write-BindInfo "从源码 $SourceRoot 构建 $CommandName（${TargetOS}/${Arch}）..."
  $prevCgo = $env:CGO_ENABLED
  $prevOs = $env:GOOS
  $prevArch = $env:GOARCH
  try {
    $env:CGO_ENABLED = "0"
    $env:GOOS = $TargetOS
    $env:GOARCH = $Arch
    Push-Location $SourceRoot
    & go build -o $OutFile "./cmd/$CommandName"
    return ($LASTEXITCODE -eq 0 -and (Test-Path -LiteralPath $OutFile -PathType Leaf) -and ((Get-Item -LiteralPath $OutFile).Length -gt 0))
  } catch {
    return $false
  } finally {
    Pop-Location
    $env:CGO_ENABLED = $prevCgo
    $env:GOOS = $prevOs
    $env:GOARCH = $prevArch
  }
}

$Arch = Get-RunnerArch
$UserHome = if (-not [string]::IsNullOrWhiteSpace($env:USERPROFILE)) { $env:USERPROFILE } else { $HOME }
if ($Pool) {
  $RunnerHome = Join-Path $UserHome ".agentflow-pool-runner"
  $OtherRunnerHome = Join-Path $UserHome ".agentflow-runner"
  if ([string]::IsNullOrWhiteSpace($BinDir)) {
    $BinDir = Join-Path $RunnerHome "bin"
  }
  $TaskName = "LoopForgeAgentFlowPoolRunner"
} else {
  $RunnerHome = Join-Path $UserHome ".agentflow-runner"
  $OtherRunnerHome = Join-Path $UserHome ".agentflow-pool-runner"
  if ([string]::IsNullOrWhiteSpace($BinDir)) {
    $BinDir = Join-Path $UserHome ".local\bin"
  }
  $TaskName = "LoopForgeAgentFlowRunner"
}
$EnvFile = Join-Path $RunnerHome "env"
$StateFile = Join-Path $RunnerHome "state.json"
$Binary = Join-Path $BinDir "agentflow-runner.exe"
$GateBinaryPattern = Join-Path $BinDir "agentflow-gate-mcp-{os}-{arch}.exe"
$RunnerBinaryPattern = Join-Path $BinDir "agentflow-runner-{os}-{arch}"
$BackgroundScript = Join-Path $RunnerHome "run-service.ps1"
$BackgroundPid = Join-Path $RunnerHome "service.pid"

if ($From -or $DownloadUrl -or $Source) {
  $NoAutoUpdate = $true
}

if ($Workspace -and ($Upgrade -or $Uninstall)) {
  Exit-BindFail "-Workspace 仅用于初次接入执行机器"
}
if ($Workspace -and -not (Test-WindowsAbsolutePath $Workspace)) {
  Exit-BindFail "-Workspace 需要执行机器上的绝对路径（例如 D:\loopforge-workspaces）"
}

# ---------- 卸载 ----------
if ($Uninstall) {
  Write-BindInfo "停止并移除 agentflow-runner..."
  $removedTask = Remove-RunnerScheduledTask
  $removedRunKey = Remove-RunnerRegistryAutostart
  Stop-RunnerProcesses

  if (Test-Path -LiteralPath $StateFile -PathType Leaf) {
    try {
      $stateObj = (Get-Content -LiteralPath $StateFile -Raw -Encoding UTF8) | ConvertFrom-Json
      $serverFromState = [string]$stateObj.serverUrl
      $sessionToken = [string]$stateObj.sessionToken
      if (-not $serverFromState -and (Test-Path -LiteralPath $EnvFile -PathType Leaf)) {
        $serverFromState = Read-EnvValue -PathValue $EnvFile -Key "AGENTFLOW_SERVER_URL"
      }
      if ($sessionToken -and $serverFromState) {
        Write-BindInfo "通知平台注销机器..."
        try {
          Invoke-RestMethod -Uri "$($serverFromState.TrimEnd('/'))/runners/deregister" -Method Post `
            -Headers @{ Authorization = "Bearer $sessionToken" } -ContentType "application/json" -Body "{}" -ErrorAction Stop | Out-Null
          Write-BindInfo "平台已注销机器"
        } catch {
          Write-BindInfo "通知平台失败（可能是网络问题，服务端会通过心跳超时自动清理）"
        }
      }
    } catch {}
  }

  if ($removedTask) { Write-BindInfo "已移除计划任务 $TaskName" }
  if ($removedRunKey) { Write-BindInfo "已移除当前用户自启项" }

  if (-not (Test-Path -LiteralPath $OtherRunnerHome) -and (Get-Command docker -ErrorAction SilentlyContinue)) {
    try {
      $containers = & docker ps -aq --filter "name=^/agentflow-rt-" 2>$null
      foreach ($c in $containers) {
        if (-not [string]::IsNullOrWhiteSpace($c)) {
          $null = & docker rm -f $c.Trim() 2>$null
        }
      }
      $images = & docker images --format "{{.Repository}}" 2>$null
      foreach ($img in $images) {
        if ($img -match '^agentflow-tmp-rt-') {
          $null = & docker rmi -f $img.Trim() 2>$null
        }
      }
      Write-BindInfo "已清理 runner Docker 沙箱和临时镜像"
    } catch {}
  }

  if (Test-Path -LiteralPath $BinDir -PathType Container) {
    Get-ChildItem -LiteralPath $BinDir -Filter "agentflow-runner.exe*" -ErrorAction SilentlyContinue | Remove-Item -Force -ErrorAction SilentlyContinue
    Get-ChildItem -LiteralPath $BinDir -Filter "agentflow-runner-linux-*" -ErrorAction SilentlyContinue | Remove-Item -Force -ErrorAction SilentlyContinue
    Get-ChildItem -LiteralPath $BinDir -Filter "agentflow-gate-mcp-*.exe*" -ErrorAction SilentlyContinue | Remove-Item -Force -ErrorAction SilentlyContinue
    Get-ChildItem -LiteralPath $BinDir -Filter "agentflow-gate-mcp-linux-*" -ErrorAction SilentlyContinue | Remove-Item -Force -ErrorAction SilentlyContinue
  }
  if (Test-Path -LiteralPath $RunnerHome) {
    Remove-Item -LiteralPath $RunnerHome -Recurse -Force -ErrorAction SilentlyContinue
  }
  Write-BindInfo "已删除二进制 $Binary"
  Write-BindInfo "已删除配置目录 $RunnerHome"
  Write-BindInfo "卸载完成。"
  exit 0
}

if ($Upgrade) {
  if (-not (Test-Path -LiteralPath $EnvFile -PathType Leaf) -or -not (Test-Path -LiteralPath $StateFile -PathType Leaf) -or -not (Test-Path -LiteralPath $Binary -PathType Leaf)) {
    Exit-BindFail "未发现完整的 runner 安装，无法原地升级"
  }
  if ([string]::IsNullOrWhiteSpace($Server)) {
    $Server = Read-EnvValue -PathValue $EnvFile -Key "AGENTFLOW_SERVER_URL"
  }
} else {
  if ([string]::IsNullOrWhiteSpace($Token)) {
    Exit-BindFail "必须提供 -Token（执行器绑定码，或管理员下发的接入令牌）"
  }
}

if ([string]::IsNullOrWhiteSpace($Server)) {
  Exit-BindFail "必须提供 -Server <平台地址或主机名>"
}
if ($Server -notmatch '^https?://') {
  if ($Server -match '^[a-zA-Z][a-zA-Z0-9+.-]*://') {
    Exit-BindFail "-Server 仅支持 http://、https:// 或不带协议的主机名"
  }
  $Server = "https://$Server"
}
$Server = $Server.TrimEnd('/')
if ($Server -match '^http://') {
  Write-BindWarn "使用明文 HTTP，绑定码和任务通信仅适用于可信内网"
}

if ($Concurrency -lt 1) { $Concurrency = 1 }
if ($Workspace) {
  New-Item -ItemType Directory -Path $Workspace -Force | Out-Null
}

# ---------- 0. 预检本机 CLI ----------
Add-WindowsCLISearchPaths
Write-BindInfo "检测本机 Agent CLI..."
foreach ($cli in @("claude", "codex", "codebuddy")) {
  $found = Get-Command $cli -ErrorAction SilentlyContinue | Select-Object -First 1
  if ($found) {
    $ver = ""
    try {
      $ver = (& $found.Source --version 2>$null | Select-Object -First 1)
    } catch {}
    if ([string]::IsNullOrWhiteSpace($ver)) { $ver = "版本未知" }
    Write-BindInfo "  发现 ${cli}: $($found.Source)（$ver）"
  } else {
    Write-BindInfo "  提示: 未找到 $cli，该 CLI 不会接入平台（可先完成 CLI 登录后重新执行本脚本）"
  }
}

# ---------- 0.5 Agent 浏览器 ----------
$browserMode = ([string]$env:AGENTFLOW_BROWSER).Trim().ToLowerInvariant()
if ($browserMode -in @("off", "0", "false", "no")) {
  Write-BindInfo "AGENTFLOW_BROWSER=$env:AGENTFLOW_BROWSER，跳过 Agent 浏览器检测"
} else {
  Write-BindInfo "检测 Agent 浏览器..."
  $chromium = Find-HostChromium
  if ($chromium) {
    Write-BindInfo "  发现 Chromium: $chromium"
  } elseif (Get-Command npx -ErrorAction SilentlyContinue) {
    Write-BindInfo "  未找到 Chromium，尝试安装 Playwright Chromium 到用户缓存..."
    try {
      if (-not $env:PLAYWRIGHT_DOWNLOAD_HOST) {
        $env:PLAYWRIGHT_DOWNLOAD_HOST = "https://npmmirror.com/mirrors/playwright"
      }
      $null = & npx -y playwright install chromium 2>$null
    } catch {}
    $chromium = Find-HostChromium
    if ($chromium) {
      Write-BindInfo "  已安装 Chromium: $chromium"
    } else {
      Write-BindInfo "  提示: Chromium 安装失败，本机执行的任务将没有浏览器工具（Docker 沙箱不受影响）"
    }
  } else {
    Write-BindInfo "  提示: 未找到 Chromium 且无 npx，本机执行的任务将没有浏览器工具；安装 Chrome/Edge 后重跑本脚本即可"
  }
}

# ---------- 1. 安装二进制 ----------
New-Item -ItemType Directory -Path $BinDir -Force | Out-Null
$RunnerTemp = Join-Path $BinDir ".agentflow-runner.$PID.tmp"
$GateTemp = Join-Path $BinDir ".agentflow-gate-mcp.$PID.tmp"
$SourceDir = if ($Source) { $Source } else { (Get-Location).Path }

try {
  if ($From) {
    if (-not (Test-Path -LiteralPath $From -PathType Leaf)) {
      Exit-BindFail "本地二进制不存在: $From"
    }
    Copy-Item -LiteralPath $From -Destination $RunnerTemp -Force
  } elseif ($DownloadUrl) {
    $resolvedUrl = $DownloadUrl.Replace("{os}", "windows").Replace("{arch}", $Arch)
    Write-BindInfo "从 $resolvedUrl 下载 agentflow-runner（windows/$Arch）..."
    if (-not (Invoke-DownloadFile -Url $resolvedUrl -OutFile $RunnerTemp) -or -not (Test-PEBinary $RunnerTemp)) {
      Exit-BindFail "从自定义地址下载有效 Windows Runner 二进制失败: $resolvedUrl"
    }
  } else {
    $runnerUrl = "$Server/runners/agentflow-runner?os=windows&arch=$Arch"
    Write-BindInfo "从 $runnerUrl 下载 agentflow-runner（windows/$Arch）..."
    if ((Invoke-DownloadFile -Url $runnerUrl -OutFile $RunnerTemp) -and (Test-PEBinary $RunnerTemp)) {
      # OK
    } else {
      Remove-Item -LiteralPath $RunnerTemp -Force -ErrorAction SilentlyContinue
      $NoAutoUpdate = $true
      if (-not (Build-RunnerFromSource -TargetOS "windows" -SourceRoot $SourceDir -CommandName "agentflow-runner" -OutFile $RunnerTemp)) {
        Exit-BindFail "平台未提供 Windows 二进制且无法从源码构建。请让管理员配置 AGENTFLOW_RUNNER_BINARY / AGENTFLOW_SOURCE_ROOT，或使用 -From / -Source。"
      }
    }
  }

  $GateTarget = $GateBinaryPattern.Replace("{os}", "windows").Replace("{arch}", $Arch)
  $gateUrl = "$Server/runners/agentflow-gate-mcp?os=windows&arch=$Arch"
  Write-BindInfo "从 $Server 下载 Gate MCP（windows/$Arch）..."
  if ((Invoke-DownloadFile -Url $gateUrl -OutFile $GateTemp) -and (Test-PEBinary $GateTemp)) {
    Publish-BinaryFile -TempPath $GateTemp -TargetPath $GateTarget
  } elseif (Build-RunnerFromSource -TargetOS "windows" -SourceRoot $SourceDir -CommandName "agentflow-gate-mcp" -OutFile $GateTemp) {
    Publish-BinaryFile -TempPath $GateTemp -TargetPath $GateTarget
  } elseif ($From -and (Test-Path -LiteralPath $GateTarget -PathType Leaf) -and ((Get-Item -LiteralPath $GateTarget).Length -gt 0)) {
    Write-BindInfo "保留本地已就绪的 Gate MCP: $GateTarget"
  } else {
    Exit-BindFail "无法获取 Windows/$Arch Gate MCP 二进制（请确认平台已开启分发或提供本地源码）"
  }

  $ConfiguredRunnerHelper = ""
  if (Get-Command docker -ErrorAction SilentlyContinue) {
    $LinuxRunnerTarget = $RunnerBinaryPattern.Replace("{os}", "linux").Replace("{arch}", $Arch)
    $LinuxGateTarget = (Join-Path $BinDir "agentflow-gate-mcp-linux-$Arch")
    $linuxRunnerTemp = Join-Path $BinDir ".agentflow-runner-linux.$PID.tmp"
    $linuxGateTemp = Join-Path $BinDir ".agentflow-gate-linux.$PID.tmp"
    if ((Invoke-DownloadFile -Url "$Server/runners/agentflow-runner?os=linux&arch=$Arch" -OutFile $linuxRunnerTemp) -and (Test-ELFBinary $linuxRunnerTemp)) {
      Publish-BinaryFile -TempPath $linuxRunnerTemp -TargetPath $LinuxRunnerTarget
      $ConfiguredRunnerHelper = $RunnerBinaryPattern
    } else {
      Remove-Item -LiteralPath $linuxRunnerTemp -Force -ErrorAction SilentlyContinue
      Write-BindWarn "未获取到 Linux/$Arch Docker Git/MCP helper；仅影响 Docker Desktop 容器沙箱"
    }
    if ((Invoke-DownloadFile -Url "$Server/runners/agentflow-gate-mcp?os=linux&arch=$Arch" -OutFile $linuxGateTemp) -and (Test-ELFBinary $linuxGateTemp)) {
      Publish-BinaryFile -TempPath $linuxGateTemp -TargetPath $LinuxGateTarget
    } else {
      Remove-Item -LiteralPath $linuxGateTemp -Force -ErrorAction SilentlyContinue
    }
  }

  Publish-BinaryFile -TempPath $RunnerTemp -TargetPath $Binary
} finally {
  Remove-Item -LiteralPath $RunnerTemp -Force -ErrorAction SilentlyContinue
  Remove-Item -LiteralPath $GateTemp -Force -ErrorAction SilentlyContinue
}

if ($Upgrade) {
  $upgradeLog = Join-Path $RunnerHome "runner.log"
  if (Test-Path -LiteralPath $BackgroundScript -PathType Leaf) {
    try {
      $rawWrapper = Get-Content -LiteralPath $BackgroundScript -Raw -Encoding UTF8
      if ($rawWrapper -match "& '([^']+)' @runArgs >> '([^']+)' 2>&1") {
        $oldLine = $Matches[0]
        $newLine = "& '$($Matches[1])' @runArgs 2>&1 | ForEach-Object { `"`$_`" } | Out-File -LiteralPath '$($Matches[2])' -Append -Encoding utf8"
        Write-Utf8BomFile -PathValue $BackgroundScript -Content $rawWrapper.Replace($oldLine, $newLine)
      }
    } catch {}
  }
  $restarted = $false
  if (Get-Command Get-ScheduledTask -ErrorAction SilentlyContinue) {
    $task = Get-ScheduledTask -TaskName $TaskName -ErrorAction SilentlyContinue
    if ($task) {
      Stop-ScheduledTask -TaskName $TaskName -ErrorAction SilentlyContinue
      Stop-RunnerProcesses
      if (Test-Path -LiteralPath $upgradeLog -PathType Leaf) {
        try {
          $hdr = [System.IO.File]::ReadAllBytes($upgradeLog)
          if ($hdr.Length -ge 2 -and $hdr[0] -eq 0xFF -and $hdr[1] -eq 0xFE) {
            Write-Utf8BomFile -PathValue $upgradeLog -Content ([System.Text.Encoding]::Unicode.GetString($hdr, 2, $hdr.Length - 2))
          }
        } catch {}
      }
      if (Test-Path -LiteralPath $BackgroundScript -PathType Leaf) {
        $headless = Get-HeadlessPowerShellSpec -ScriptPath $BackgroundScript
        $upgradeAction = New-ScheduledTaskAction -Execute $headless.Conhost -Argument $headless.TaskArgument
        $upgradeSettings = New-RunnerScheduledTaskSettings
        Set-ScheduledTask -TaskName $TaskName -Action $upgradeAction -Settings $upgradeSettings -ErrorAction SilentlyContinue | Out-Null
      }
      Start-ScheduledTask -TaskName $TaskName
      Write-BindInfo "已原地升级并重启计划任务 $TaskName；机器绑定和工作区保持不变"
      $restarted = $true
    }
  }
  if (-not $restarted -and (Test-Path -LiteralPath $BackgroundScript -PathType Leaf)) {
    Stop-RunnerProcesses
    $headless = Get-HeadlessPowerShellSpec -ScriptPath $BackgroundScript
    Start-Process -FilePath $headless.Conhost -ArgumentList $headless.ProcessArgumentList -WindowStyle Hidden | Out-Null
    Write-BindInfo "已原地升级并重启后台进程；机器绑定和工作区保持不变"
    $restarted = $true
  }
  if (-not $restarted) {
    Write-BindInfo "已原地升级 runner；请重启前台运行的旧进程以启用新版"
  }
  exit 0
}

# ---------- 2. 写入配置 ----------
$RunnerName = if ([string]::IsNullOrWhiteSpace($Name)) { $env:COMPUTERNAME } else { $Name }
$DefaultWorkspace = if ($Workspace) { $Workspace } else { Join-Path $RunnerHome "workspace" }
New-Item -ItemType Directory -Path $RunnerHome -Force | Out-Null
New-Item -ItemType Directory -Path $DefaultWorkspace -Force | Out-Null
if ($Token.StartsWith("bind-")) {
  Remove-Item -LiteralPath $StateFile -Force -ErrorAction SilentlyContinue
}

$envLines = @(
  "AGENTFLOW_SERVER_URL=$Server"
  "AGENTFLOW_RUNNER_BOOTSTRAP_TOKEN=$Token"
  "AGENTFLOW_RUNNER_NAME=$RunnerName"
  "AGENTFLOW_RUNNER_CONCURRENCY=$Concurrency"
  "AGENTFLOW_GATE_MCP_BINARY=$GateBinaryPattern"
  "AGENTFLOW_RUNNER_BINARY=$ConfiguredRunnerHelper"
)
if ($Workspace) {
  $envLines += "AGENTFLOW_RUNNER_WORKSPACE=$Workspace"
}
Write-Utf8NoBomFile -PathValue $EnvFile -Content (($envLines -join "`r`n") + "`r`n")
Protect-PrivateFile -PathValue $EnvFile
Write-BindInfo "配置已写入 $EnvFile（已收紧为当前用户权限）"

$env:AGENTFLOW_GATE_MCP_BINARY = $GateBinaryPattern
if ($ConfiguredRunnerHelper) {
  $env:AGENTFLOW_RUNNER_BINARY = $ConfiguredRunnerHelper
}

# ---------- 3. 注册 / 启动 ----------
$RunArgs = @("-server", $Server, "-token", $Token, "-name", $RunnerName, "-concurrency", "$Concurrency", "-state", $StateFile)
if ($Workspace) {
  $RunArgs += @("--workspace", $Workspace)
}
if ($NoAutoUpdate) {
  $RunArgs += "-auto-update=false"
}

if ($NoStart) {
  Write-BindInfo "已完成安装与配置（-NoStart，未启动）。手动启动："
  Write-BindInfo "  & '$Binary' $($RunArgs -join ' ')"
  exit 0
}

if ($Service) {
  Stop-RunnerProcesses
  $escapedArgs = ($RunArgs | ForEach-Object { "'" + $_.Replace("'", "''") + "'" }) -join ", "
  $userPathEscaped = ($env:PATH).Replace("'", "''")
  $gateEscaped = $GateBinaryPattern.Replace("'", "''")
  $helperEscaped = $ConfiguredRunnerHelper.Replace("'", "''")
  $binEscaped = $Binary.Replace("'", "''")
  $pidEscaped = $BackgroundPid.Replace("'", "''")
  $logEscaped = (Join-Path $RunnerHome "runner.log").Replace("'", "''")
  $scriptBody = @"
Set-Content -LiteralPath '$pidEscaped' -Value `$PID -Encoding ASCII
`$env:PATH = '$userPathEscaped'
`$env:AGENTFLOW_GATE_MCP_BINARY = '$gateEscaped'
if ('$helperEscaped') { `$env:AGENTFLOW_RUNNER_BINARY = '$helperEscaped' }
`$env:AGENTFLOW_RUNNER_SUPERVISED = '1'
`$runArgs = @($escapedArgs)
while (`$true) {
  try {
    & '$binEscaped' @runArgs 2>&1 | ForEach-Object { "`$_" } | Out-File -LiteralPath '$logEscaped' -Append -Encoding utf8
  } catch {}
  Start-Sleep -Seconds 5
}
"@
  Write-Utf8BomFile -PathValue $BackgroundScript -Content $scriptBody
  $headless = Get-HeadlessPowerShellSpec -ScriptPath $BackgroundScript

  $registeredTask = $false
  if (Get-Command Register-ScheduledTask -ErrorAction SilentlyContinue) {
    try {
      $userId = [System.Security.Principal.WindowsIdentity]::GetCurrent().Name
      $action = New-ScheduledTaskAction -Execute $headless.Conhost -Argument $headless.TaskArgument
      $trigger = New-ScheduledTaskTrigger -AtLogOn -User $userId
      $settings = New-RunnerScheduledTaskSettings
      $principal = New-ScheduledTaskPrincipal -UserId $userId -LogonType Interactive -RunLevel Limited
      Register-ScheduledTask -TaskName $TaskName -Action $action -Trigger $trigger -Settings $settings -Principal $principal -Force | Out-Null
      Start-ScheduledTask -TaskName $TaskName
      $registeredTask = $true
      Write-BindInfo "计划任务服务已安装并启动（$TaskName，日志: $RunnerHome\runner.log）"
    } catch {
      Write-BindWarn "注册计划任务失败，降级为当前用户后台运行: $($_.Exception.Message)"
    }
  }
  if (-not $registeredTask) {
    $runKey = "HKCU:\Software\Microsoft\Windows\CurrentVersion\Run"
    try {
      if (-not (Test-Path -LiteralPath $runKey)) { New-Item -Path $runKey -Force | Out-Null }
      Set-ItemProperty -Path $runKey -Name $TaskName -Value $headless.RunKeyCommand
    } catch {}
    Start-Process -FilePath $headless.Conhost -ArgumentList $headless.ProcessArgumentList -WindowStyle Hidden | Out-Null
    Write-BindInfo "已在后台启动，日志: $RunnerHome\runner.log"
  }
  if ($Pool) {
    Write-BindInfo "卸载方式：& ([scriptblock]::Create((irm '$Server/runners/install.ps1'))) -Pool -Uninstall"
  } else {
    Write-BindInfo "卸载方式：& ([scriptblock]::Create((irm '$Server/runners/install.ps1'))) -Uninstall"
  }
  exit 0
}

Write-BindInfo "前台启动 agentflow-runner（Ctrl+C 停止；常驻请加 -Service）..."
& $Binary @RunArgs
exit $LASTEXITCODE

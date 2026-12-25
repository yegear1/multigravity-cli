<#
.SYNOPSIS
  Multigravity E2E Sandbox & Blind-Vault Helper (Windows / PowerShell).
  Parity counterpart: e2e-sandbox.sh (Linux / Bash).

.DESCRIPTION
  Subcommands:
    init [run_id]                     Create isolated sandbox, git repo, port & token file
    check-tauri-diff [base_ref]       Exit 0 if desktop/src-tauri/ changed, 10 if unchanged
    vault-check <qa_home> <profile>   Blindly check auth status & vault presence (no secrets printed)
    capture-cursor <run_dir>          Save current dev-logs latest_id cursor to state dir
    capture-devlogs <run_dir> [level] [out_name]  Save delta Markdown summary + error count
    teardown <run_dir>                Stop recorded daemon PID and remove sandbox directory
#>

param(
    [Parameter(Position = 0)]
    [string]$Command = "help",

    [Parameter(Position = 1)]
    [string]$Arg1 = "",

    [Parameter(Position = 2)]
    [string]$Arg2 = "",

    [Parameter(Position = 3)]
    [string]$Arg3 = ""
)

$ErrorActionPreference = "Stop"

$ScriptDir = Split-Path -Parent $MyInvocation.MyCommand.Path
$RepoRoot = (Resolve-Path (Join-Path $ScriptDir "..\..\..")).Path

function Find-MultigravityBin {
    if ($env:MULTIGRAVITY_BIN -and (Test-Path $env:MULTIGRAVITY_BIN)) {
        return $env:MULTIGRAVITY_BIN
    }
    $LocalBin = Join-Path $RepoRoot "bin\multigravity.exe"
    if (Test-Path $LocalBin) {
        return $LocalBin
    }
    $Cmd = Get-Command multigravity -ErrorAction SilentlyContinue
    if ($Cmd) {
        return $Cmd.Source
    }
    throw "multigravity binary not found (set MULTIGRAVITY_BIN or build bin\multigravity.exe)"
}

function Get-FreePort {
    $Listener = [System.Net.Sockets.TcpListener]::new([System.Net.IPAddress]::Loopback, 0)
    $Listener.Start()
    $Port = ([System.Net.IPEndPoint]$Listener.LocalEndpoint).Port
    $Listener.Stop()
    return $Port
}

function New-RandomTokenHex {
    $Bytes = New-Object byte[] 24
    $Rng = [System.Security.Cryptography.RandomNumberGenerator]::Create()
    try {
        $Rng.GetBytes($Bytes)
    } finally {
        $Rng.Dispose()
    }
    return ([System.BitConverter]::ToString($Bytes)).Replace("-", "").ToLowerInvariant()
}

function Set-OwnerOnlyAcl([string]$Path) {
    $User = [System.Security.Principal.WindowsIdentity]::GetCurrent().Name
    & icacls $Path /inheritance:r /grant:r "${User}:(R,W)" | Out-Null
}

function Invoke-Init([string]$RunId) {
    if ([string]::IsNullOrWhiteSpace($RunId)) {
        $RunId = "{0}-{1}" -f (Get-Date -Format "yyyyMMdd-HHmmss"), $PID
    }
    if ($RunId -notmatch '^[a-zA-Z0-9][a-zA-Z0-9_-]*$') {
        throw "invalid run_id '$RunId'"
    }

    $BaseTmp = [System.IO.Path]::GetTempPath().TrimEnd('\', '/')
    $RunDir = Join-Path $BaseTmp "mg-e2e-$RunId"
    $ProfilesDir = Join-Path $RunDir "profiles"
    $SandboxRepo = Join-Path $RunDir "sandbox-repo"
    $EvidenceDir = Join-Path $RunDir "evidence"

    New-Item -ItemType Directory -Force -Path $ProfilesDir, $SandboxRepo, $EvidenceDir | Out-Null

    Push-Location $SandboxRepo
    try {
        & git init -q -b main 2>$null
        if ($LASTEXITCODE -ne 0) { & git init -q }
        & git config user.name "Multigravity E2E"
        & git config user.email "e2e@localhost.invalid"
        Set-Content -Path "README.md" -Value "# E2E Sandbox Repository" -Encoding UTF8
        Set-Content -Path "sample.txt" -Value "hello e2e" -Encoding UTF8
        & git add README.md sample.txt
        & git commit -q -m "chore: seed e2e sandbox repo"
    } finally {
        Pop-Location
    }

    $Port = Get-FreePort
    $TokenFile = Join-Path $RunDir "token.txt"
    $Token = New-RandomTokenHex
    Set-Content -Path $TokenFile -Value $Token -NoNewline -Encoding ASCII
    try { Set-OwnerOnlyAcl $TokenFile } catch { }

    $StatePath = Join-Path $RunDir "state.env"
    @(
        "RUN_ID=$RunId"
        "RUN_DIR=$RunDir"
        "MULTIGRAVITY_HOME=$ProfilesDir"
        "SANDBOX_REPO=$SandboxRepo"
        "EVIDENCE_DIR=$EvidenceDir"
        "MULTIGRAVITY_PORT=$Port"
        "MULTIGRAVITY_API_URL=http://127.0.0.1:$Port"
        "TOKEN_FILE=$TokenFile"
    ) | Set-Content -Path $StatePath -Encoding UTF8
    try { Set-OwnerOnlyAcl $StatePath } catch { }

    Write-Output $RunDir
}

function Invoke-CheckTauriDiff([string]$BaseRef) {
    if ([string]::IsNullOrWhiteSpace($BaseRef)) {
        $BaseRef = "HEAD"
    }

    if ($BaseRef -eq "HEAD") {
        $Changed = & git -C $RepoRoot status --porcelain -- desktop/src-tauri/ 2>$null
    } else {
        $Changed = & git -C $RepoRoot diff --name-only $BaseRef -- desktop/src-tauri/ 2>$null
    }

    if ($Changed) {
        Write-Output "LAYER_C_REQUIRED"
        exit 0
    }
    Write-Output "LAYER_C_SKIPPED (no desktop/src-tauri changes)"
    exit 10
}

function Invoke-VaultCheck([string]$QaHome, [string]$Profile) {
    if ([string]::IsNullOrWhiteSpace($QaHome) -or [string]::IsNullOrWhiteSpace($Profile)) {
        throw "usage: e2e-sandbox.ps1 vault-check <qa_home> <profile>"
    }
    if ($Profile -notmatch '^[a-zA-Z0-9][a-zA-Z0-9-]*$') {
        throw "invalid profile name '$Profile'"
    }

    $MgBin = Find-MultigravityBin
    $PrevHome = $env:MULTIGRAVITY_HOME
    $PrevForce = $env:GEMINI_FORCE_FILE_STORAGE
    try {
        $env:MULTIGRAVITY_HOME = $QaHome
        $env:GEMINI_FORCE_FILE_STORAGE = "true"
        $StatusOut = (& $MgBin login status $Profile --json 2>$null) -join "`n"
        if ($LASTEXITCODE -eq 0 -and ($StatusOut -match '"authenticated"\s*:\s*true')) {
            Write-Output "AUTHENTICATED"
            exit 0
        }
    } finally {
        $env:MULTIGRAVITY_HOME = $PrevHome
        $env:GEMINI_FORCE_FILE_STORAGE = $PrevForce
    }

    $VaultFound = $false
    if ($env:MULTIGRAVITY_E2E_VAULT_DIR) {
        if ((Test-Path (Join-Path $env:MULTIGRAVITY_E2E_VAULT_DIR "$Profile.env")) -or
            (Test-Path (Join-Path $env:MULTIGRAVITY_E2E_VAULT_DIR "$Profile.json"))) {
            $VaultFound = $true
        }
    }
    if (-not $VaultFound -and $env:MULTIGRAVITY_E2E_VAULT_FILE -and (Test-Path $env:MULTIGRAVITY_E2E_VAULT_FILE)) {
        $KeyPrefix = $Profile.Replace('-', '_')
        $Escaped = [regex]::Escape($KeyPrefix)
        $EscapedRaw = [regex]::Escape($Profile)
        if (Select-String -Path $env:MULTIGRAVITY_E2E_VAULT_FILE -Pattern "^(E2E_)?($Escaped|$EscapedRaw)_" -Quiet) {
            $VaultFound = $true
        }
    }

    if ($VaultFound) {
        Write-Output "VAULT_PRESENT_NEEDS_LOGIN"
        exit 2
    }

    Write-Output "NEEDS_HUMAN_LOGIN"
    exit 3
}

function Read-StateEnv([string]$RunDir) {
    $StatePath = Join-Path $RunDir "state.env"
    if (-not (Test-Path $StatePath)) {
        throw "state.env not found in $RunDir"
    }
    $Map = @{}
    foreach ($Line in Get-Content -Path $StatePath) {
        $Idx = $Line.IndexOf('=')
        if ($Idx -gt 0) {
            $Map[$Line.Substring(0, $Idx)] = $Line.Substring($Idx + 1)
        }
    }
    return $Map
}

function Invoke-CaptureCursor([string]$RunDir) {
    if ([string]::IsNullOrWhiteSpace($RunDir)) {
        throw "usage: e2e-sandbox.ps1 capture-cursor <run_dir>"
    }
    $State = Read-StateEnv $RunDir
    $ApiUrl = $State["MULTIGRAVITY_API_URL"]
    $Token = (Get-Content -Path $State["TOKEN_FILE"] -Raw).Trim()
    $Resp = Invoke-RestMethod -Uri "$ApiUrl/api/v1/dev/logs?limit=1" -Headers @{ Authorization = "Bearer $Token" } -Method Get
    $Cursor = 0
    if ($Resp.data -and $null -ne $Resp.data.latest_id) {
        $Cursor = [int64]$Resp.data.latest_id
    }
    Set-Content -Path (Join-Path $RunDir "devlogs.cursor") -Value "$Cursor" -Encoding ASCII
    Write-Output "$Cursor"
}

function Invoke-CaptureDevLogs([string]$RunDir, [string]$Level, [string]$OutName) {
    if ([string]::IsNullOrWhiteSpace($RunDir)) {
        throw "usage: e2e-sandbox.ps1 capture-devlogs <run_dir> [level] [out_name]"
    }
    if ([string]::IsNullOrWhiteSpace($Level)) { $Level = "warn" }
    if ([string]::IsNullOrWhiteSpace($OutName)) { $OutName = "dev-logs-summary.md" }

    $State = Read-StateEnv $RunDir
    $ApiUrl = $State["MULTIGRAVITY_API_URL"]
    $EvidenceDir = $State["EVIDENCE_DIR"]
    $Token = (Get-Content -Path $State["TOKEN_FILE"] -Raw).Trim()
    $Cursor = "0"
    $CursorFile = Join-Path $RunDir "devlogs.cursor"
    if (Test-Path $CursorFile) {
        $Cursor = (Get-Content -Path $CursorFile -Raw).Trim()
    }
    $MgBin = Find-MultigravityBin
    New-Item -ItemType Directory -Force -Path $EvidenceDir | Out-Null
    $OutPath = Join-Path $EvidenceDir $OutName

    & $MgBin dev-logs --url $ApiUrl --token $Token --since-id $Cursor --level $Level --include-crash --format markdown |
        Set-Content -Path $OutPath -Encoding UTF8

    $JsonRaw = (& $MgBin dev-logs --url $ApiUrl --token $Token --since-id $Cursor --level $Level --include-crash --json) -join "`n"
    $Parsed = $JsonRaw | ConvertFrom-Json
    $Payload = if ($Parsed.data) { $Parsed.data } else { $Parsed }
    $Entries = @()
    if ($Payload.entries) { $Entries = @($Payload.entries) }
    $ErrCount = ($Entries | Where-Object { "$($_.level)".ToLowerInvariant() -in @("error", "fatal", "panic") }).Count
    $LatestId = if ($null -ne $Payload.latest_id) { [int64]$Payload.latest_id } else { 0 }

    Write-Output "SAVED=$OutPath SINCE_ID=$Cursor LATEST_ID=$LatestId ENTRIES=$($Entries.Count) ERRORS=$ErrCount"
}

function Invoke-Teardown([string]$RunDir) {
    if ([string]::IsNullOrWhiteSpace($RunDir)) {
        throw "usage: e2e-sandbox.ps1 teardown <run_dir>"
    }
    if (-not (Test-Path $RunDir)) {
        Write-Output "already removed: $RunDir"
        exit 0
    }

    $ResolvedDir = (Resolve-Path $RunDir).Path
    $ResolvedBase = (Resolve-Path ([System.IO.Path]::GetTempPath())).Path.TrimEnd('\', '/')
    $AllowedPrefix = "$ResolvedBase\mg-e2e-"

    if (-not $ResolvedDir.StartsWith($AllowedPrefix, [System.StringComparison]::OrdinalIgnoreCase)) {
        throw "refusing to delete path outside ${AllowedPrefix}*: $ResolvedDir"
    }

    $PidFile = Join-Path $ResolvedDir "daemon.pid"
    if (Test-Path $PidFile) {
        $RawPid = (Get-Content -Path $PidFile -Raw).Trim()
        if ($RawPid -match '^\d+$') {
            $Proc = Get-Process -Id ([int]$RawPid) -ErrorAction SilentlyContinue
            if ($Proc) {
                Stop-Process -Id $Proc.Id -Force -ErrorAction SilentlyContinue
            }
        }
    }

    Remove-Item -Path $ResolvedDir -Recurse -Force
    Write-Output "CLEANED: $ResolvedDir"
}

switch ($Command.ToLowerInvariant()) {
    "init" { Invoke-Init $Arg1 }
    "check-tauri-diff" { Invoke-CheckTauriDiff $Arg1 }
    "vault-check" { Invoke-VaultCheck $Arg1 $Arg2 }
    "capture-cursor" { Invoke-CaptureCursor $Arg1 }
    "capture-devlogs" { Invoke-CaptureDevLogs $Arg1 $Arg2 $Arg3 }
    "teardown" { Invoke-Teardown $Arg1 }
    default {
        Write-Output "usage: e2e-sandbox.ps1 <init|check-tauri-diff|vault-check|capture-cursor|capture-devlogs|teardown> [args...]"
        exit 0
    }
}

<#
.SYNOPSIS
  Multigravity E2E Evidence Secret Scanner & Redactor (Windows / PowerShell).
  Parity counterpart: sanitize-check.sh (Linux / Bash).

.DESCRIPTION
  Usage:
    sanitize-check.ps1 <evidence_dir> -InPlace   Redact matching secrets in text files
    sanitize-check.ps1 <evidence_dir> -Check     Exit 1 if any secret pattern remains

  Never prints matched secret values to stdout or stderr.
#>

param(
    [Parameter(Mandatory = $true, Position = 0)]
    [string]$TargetDir,

    [switch]$InPlace,
    [switch]$Check
)

$ErrorActionPreference = "Stop"

if (-not (Test-Path -Path $TargetDir -PathType Container)) {
    throw "directory not found: $TargetDir"
}
if ($InPlace -eq $Check) {
    throw "specify exactly one of -InPlace or -Check"
}

$TextExts = @(
    ".log", ".txt", ".json", ".jsonl", ".ndjson",
    ".md", ".yaml", ".yml", ".env", ".csv", ".html", ".xml", ""
)

$Rules = @(
    @{ Name = "oauth_access_token";  Pattern = 'ya29\.[A-Za-z0-9._\-]+'; Replacement = '[redacted]' }
    @{ Name = "oauth_refresh_token"; Pattern = '1//[A-Za-z0-9._\-]{16,}'; Replacement = '[redacted]' }
    @{ Name = "bearer_header";       Pattern = '(?i)(Bearer\s+)(?!\[redacted\])[A-Za-z0-9._\-]{12,}'; Replacement = '$1[redacted]' }
    @{ Name = "csrf_flag";           Pattern = '(?i)(--csrf_token[=\s]+)(?!\[redacted\])\S+'; Replacement = '$1[redacted]' }
    @{ Name = "host_bridge_flag";    Pattern = '(?i)(--host_bridge_token[=\s]+)(?!\[redacted\])\S+'; Replacement = '$1[redacted]' }
    @{ Name = "json_secret_field";   Pattern = '(?i)("(?:access_token|refresh_token|id_token|csrf_token|host_bridge_token|installation_id|password|client_secret)"\s*:\s*")(?!\[redacted\])[^"]{4,}(")'; Replacement = '$1[redacted]$2' }
    @{ Name = "env_secret_assign";   Pattern = '(?i)((?:MULTIGRAVITY_API_TOKEN|E2E_PASSWORD|OAUTH_TOKEN)\s*=\s*)(?!\[redacted\])\S+'; Replacement = '$1[redacted]' }
)

$Modified = 0
$Leaks = @()
$ResolvedBase = (Resolve-Path $TargetDir).Path

Get-ChildItem -Path $ResolvedBase -Recurse -File | Sort-Object FullName | ForEach-Object {
    if ($TextExts -notcontains $_.Extension.ToLowerInvariant()) {
        return
    }
    $Bytes = [System.IO.File]::ReadAllBytes($_.FullName)
    $ProbeLen = [Math]::Min($Bytes.Length, 4096)
    for ($i = 0; $i -lt $ProbeLen; $i++) {
        if ($Bytes[$i] -eq 0) { return }
    }
    $Text = [System.Text.Encoding]::UTF8.GetString($Bytes)

    if ($InPlace) {
        $Updated = $Text
        foreach ($Rule in $Rules) {
            $Updated = [regex]::Replace($Updated, $Rule.Pattern, $Rule.Replacement)
        }
        if ($Updated -ne $Text) {
            [System.IO.File]::WriteAllText($_.FullName, $Updated, [System.Text.UTF8Encoding]::new($false))
            $Modified++
        }
    } else {
        $Rel = $_.FullName.Substring($ResolvedBase.Length).TrimStart('\', '/')
        foreach ($Rule in $Rules) {
            $RuleMatches = [regex]::Matches($Text, $Rule.Pattern)
            if ($RuleMatches.Count -gt 0) {
                $Leaks += "LEAK_DETECTED file=$Rel rule=$($Rule.Name) count=$($RuleMatches.Count)"
            }
        }
    }
}

if ($InPlace) {
    Write-Output "SANITIZED_FILES=$Modified"
    exit 0
}

if ($Leaks.Count -gt 0) {
    $Leaks | ForEach-Object { [Console]::Error.WriteLine($_) }
    exit 1
}

Write-Output "SANITIZE_CHECK=CLEAN"
exit 0

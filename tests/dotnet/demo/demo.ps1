# demo.ps1 - the M48 demo's PowerShell part (W48-S10): waits for Demo.Web's
# report on <url>, then checks it as an object: both counts equal, a
# worker thread for every CPU. Prints "dndemo: ps ..." lines; exits 1 if a check fails.
# Usage: pwsh -File demo.ps1 <url>
# Docs: docs/04-plan/waves/WAVE-48-dotnet.md (S10).
param([string]$Url = 'http://127.0.0.1:8000/report.json')
$report = $null
foreach ($i in 1..600) {
    try { $report = Invoke-RestMethod -Uri $Url -TimeoutSec 5; break } catch { Start-Sleep -Seconds 1 }
}
if (-not $report) { "dndemo: ps no report"; exit 1 }
"dndemo: ps report from $($report.user) on .NET $($report.dotnet)"
$checks = [ordered]@{
    counts = $report.sequential -eq $report.parallel
    cpus   = $report.threads -eq $report.cpus
    hash   = $report.sha256 -match '^[0-9a-f]{64}$'
}
$checks.GetEnumerator() | ForEach-Object { "dndemo: ps $($_.Key) $(if ($_.Value) { 'ok' } else { 'FAIL' })" }
if ($checks.Values -contains $false) { exit 1 }
Invoke-RestMethod -Uri ($Url -replace 'report\.json$', 'seen/ps') | Out-Null
'dndemo: ps agreed {0} primes, {1:N1}x faster on {2} cpus' -f $report.parallel, ($report.sequential_ms / [math]::Max(1, $report.parallel_ms)), $report.cpus

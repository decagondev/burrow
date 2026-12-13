#!/bin/sh
# pwsh.sh - PowerShell's steps (W48-S07): pwsh (first in PATH) reports its
# version, runs object pipelines (filters, sums, groups, sorting, JSON both
# ways), lists files it made with Get-ChildItem, finds itself and a child
# it started with Get-Process and stops the child, fetches <url> with
# Invoke-WebRequest, formats a date with ICU's German culture, runs a
# script file with parameters, and runs a background job (a child pwsh)
# and a thread job. Each line is "ps: <step> <value>", the same on the host
# and on Burrow; "ps: list done" and "pwsh: list done" last. Runs on the host for the census
# (tests/regression/census-runtimes.sh) and on Burrow (make pwsh-smoke,
# against the host's lines). Writes only in <work-dir>.
# Usage: pwsh.sh <tests/runtimes/pwsh> <work-dir> <url>
# Docs: docs/04-plan/waves/WAVE-48-dotnet.md (S07).
set -e
src="$1"; work="$2"; url="$3"
rm -rf "$work" && mkdir -p "$work/files"
P="pwsh -NoLogo -NoProfile -NonInteractive"
$P -Command '
  "ps: version $($PSVersionTable.PSVersion) $($PSVersionTable.PSEdition) $($PSVersionTable.Platform)"
  $sum = (1..20 | Where-Object { $_ % 3 -eq 0 } | ForEach-Object { $_ * $_ } | Measure-Object -Sum).Sum
  "ps: pipeline sum $sum"
  $groups = "pear","fig","apple","kiwi","plum","date" | Group-Object Length | Sort-Object Name |
    ForEach-Object { "$($_.Name)=$(($_.Group | Sort-Object) -join "+")" }
  "ps: groups $($groups -join " ")"
  $json = [pscustomobject]@{ name = "burrow"; waves = 48; tags = @("go", "c") } | ConvertTo-Json -Compress
  "ps: json $json"
  $back = $json | ConvertFrom-Json
  "ps: json back $($back.name) $($back.waves + 1) $($back.tags[1])"
'
$P -Command "
  1..3 | ForEach-Object { Set-Content -Path \"$work/files/f\$_.txt\" -Value ('x' * (\$_ * 10)) }
  New-Item -ItemType Directory -Path '$work/files/sub' | Out-Null
  \$items = Get-ChildItem '$work/files' | Sort-Object Name | ForEach-Object {
    if (\$_.PSIsContainer) { \"\$(\$_.Name)/\" } else { \"\$(\$_.Name):\$(\$_.Length)\" } }
  \"ps: files \$(\$items -join ' ')\"
  \"ps: me \$((Get-Process -Id \$PID).ProcessName)\"
  \$child = Start-Process -FilePath sleep -ArgumentList 60 -PassThru
  \"ps: child seen \$([bool](Get-Process -Id \$child.Id -ErrorAction SilentlyContinue))\"
  Stop-Process -Id \$child.Id
  \$child.WaitForExit(10000) | Out-Null
  \"ps: child stopped \$(\$child.HasExited)\"
  \$ProgressPreference = 'SilentlyContinue'   # no progress bar on a terminal (Burrow's console)
  \$r = Invoke-WebRequest -Uri '$url' -UseBasicParsing
  \"ps: web \$(\$r.StatusCode) \$(\$r.Content.Trim())\"
  \"ps: culture \$((Get-Date -Year 2026 -Month 1 -Day 2).ToString('D', [cultureinfo]'de-DE'))\"
"
cat > "$work/greet.ps1" <<'EOF'
param([string]$Name, [int]$Times = 1)
function Get-Greeting([string]$Who) { "hello, $Who" }
1..$Times | ForEach-Object { "ps: script $_ $(Get-Greeting $Name)" }
EOF
$P -File "$work/greet.ps1" -Name burrow -Times 2
$P -Command '
  $j = Start-Job -ScriptBlock { 6 * 7 }
  "ps: job $($j | Wait-Job -Timeout 600 | Receive-Job) $($j.State)"
  $t = Start-ThreadJob -ScriptBlock { (1..10 | Measure-Object -Sum).Sum }
  "ps: thread job $($t | Wait-Job -Timeout 300 | Receive-Job) $($t.State)"
'
echo "ps: list done"
echo "pwsh: list done"

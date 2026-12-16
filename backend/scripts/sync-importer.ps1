# Windows equivalent of sync-importer.sh (same behaviour, same service list).
#   .\backend\scripts\sync-importer.ps1           copy into every service
#   .\backend\scripts\sync-importer.ps1 -Check    fail if a copy differs
param([switch]$Check)
$ErrorActionPreference = 'Stop'

$root = Resolve-Path (Join-Path $PSScriptRoot '..')
$src = Join-Path $root 'shared\importer'
# Keep in sync with sync-importer.sh.
$services = @('master-service', 'risk-service')

$status = 0
foreach ($svc in $services) {
    $dst = Join-Path $root "$svc\pkg\importer"
    if ($Check) {
        foreach ($f in Get-ChildItem $src -Filter *.go) {
            $d = Join-Path $dst $f.Name
            if (-not (Test-Path $d) -or (Get-FileHash $f.FullName).Hash -ne (Get-FileHash $d).Hash) {
                Write-Error "DIFFERS: $svc/pkg/importer/$($f.Name)" -ErrorAction Continue
                $status = 1
            }
        }
        if (Test-Path $dst) {
            foreach ($f in Get-ChildItem $dst -Filter *.go | Where-Object { $_.Name -notlike 'local_*' }) {
                if (-not (Test-Path (Join-Path $src $f.Name))) {
                    Write-Error "STALE: $svc/pkg/importer/$($f.Name)" -ErrorAction Continue
                    $status = 1
                }
            }
        }
    } else {
        New-Item -ItemType Directory -Force $dst | Out-Null
        Get-ChildItem $dst -Filter *.go | Where-Object { $_.Name -notlike 'local_*' } | Remove-Item -Force
        Copy-Item (Join-Path $src '*.go') $dst
        Write-Host "synced -> $svc/pkg/importer"
    }
}
exit $status

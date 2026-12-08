param(
    [switch]$SkipClean,
    [switch]$AllowMissingWinDivert
)

$ErrorActionPreference = "Stop"

$RepoRoot = Split-Path -Parent $PSScriptRoot
$BinDir = Join-Path $RepoRoot "assets\bin"
$OutDir = Join-Path $RepoRoot "build\bin"

if (Get-Process -Name Airlock -ErrorAction SilentlyContinue) {
    throw "Airlock is running. Save work in the protected apps and exit Airlock safely before building."
}

$MihomoDep = "mihomo.exe"
$WinDivertDeps = @("WinDivert.dll", "WinDivert64.sys")

if (-not (Test-Path (Join-Path $BinDir $MihomoDep))) {
    throw "Missing runtime dependency: $(Join-Path $BinDir $MihomoDep). Run scripts\fetch-deps.ps1 first."
}

$AvailableDeps = @($MihomoDep)
foreach ($dep in $WinDivertDeps) {
    $p = Join-Path $BinDir $dep
    if (Test-Path $p) {
        $AvailableDeps += $dep
    }
    elseif ($AllowMissingWinDivert) {
        Write-Warning "Optional build mode: missing $p (WinDivert driver/DLL not yet placed in assets\bin)"
    }
    else {
        throw "Missing runtime dependency: $p. Run scripts\fetch-deps.ps1 first (or pass -AllowMissingWinDivert for scaffold builds)."
    }
}

function Test-FileLocked {
    param([string]$Path)
    if (-not (Test-Path $Path)) {
        return $false
    }
    try {
        $fs = [System.IO.File]::Open($Path, [System.IO.FileMode]::Open, [System.IO.FileAccess]::ReadWrite, [System.IO.FileShare]::None)
        $fs.Close()
        return $false
    }
    catch {
        return $true
    }
}

$OutSys = Join-Path $OutDir "WinDivert64.sys"
if (Test-FileLocked (Join-Path $OutDir "Airlock.exe")) {
    throw "build\bin\Airlock.exe is in use. Close it safely before building."
}
if (-not $SkipClean -and (Test-FileLocked $OutSys)) {
    Write-Host "Note: WinDivert64.sys is currently held by the Windows kernel driver; skipping -clean and rebuilding Airlock.exe in-place." -ForegroundColor Yellow
    $SkipClean = $true
}

$env:CGO_ENABLED = "0"
$GoBin = "C:\Program Files\Go\bin"
$UserGoBin = Join-Path $env:USERPROFILE "go\bin"
if (Test-Path $GoBin) {
    $env:PATH = "$GoBin;$UserGoBin;" + $env:PATH
}

Push-Location $RepoRoot
try {
    $wailsArgs = @("build")
    if (-not $SkipClean) {
        $wailsArgs += "-clean"
    }
    Write-Host "Running: wails $($wailsArgs -join ' ') (CGO_ENABLED=0)" -ForegroundColor Cyan
    & wails @wailsArgs
    if ($LASTEXITCODE -ne 0) {
        throw "wails build failed with exit code $LASTEXITCODE"
    }

    New-Item -ItemType Directory -Force -Path $OutDir | Out-Null
    foreach ($dep in $AvailableDeps) {
        $src = Join-Path $BinDir $dep
        $dst = Join-Path $OutDir $dep
        if (Test-Path $dst) {
            $srcHash = (Get-FileHash -Path $src -Algorithm SHA256).Hash
            $dstHash = (Get-FileHash -Path $dst -Algorithm SHA256).Hash
            if ($srcHash -eq $dstHash) {
                continue
            }
        }
        Copy-Item -Path $src -Destination $dst -Force
    }

    Write-Host "`nBuild output ready in ${OutDir}:" -ForegroundColor Green
    Get-ChildItem -Path $OutDir | ForEach-Object {
        Write-Host ("  {0,-20} {1,12} bytes" -f $_.Name, $_.Length)
    }
}
finally {
    Pop-Location
}

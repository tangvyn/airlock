param(
    [string]$MakeNsisPath,
    [string]$AppExe
)

$ErrorActionPreference = "Stop"
$RepoRoot = Split-Path -Parent $PSScriptRoot
$OutDir = Join-Path $RepoRoot "build\bin"
$RuntimeDir = Join-Path $RepoRoot "assets\bin"
$InstallerScript = Join-Path $RepoRoot "build\windows\installer\airlock.nsi"
$Project = Get-Content -LiteralPath (Join-Path $RepoRoot "wails.json") -Raw -Encoding UTF8 | ConvertFrom-Json
$Version = $Project.info.productVersion

if ($Version -notmatch '^\d+\.\d+\.\d+$') {
    throw "wails.json must declare a three-part productVersion."
}

if (-not $MakeNsisPath) {
    $Compiler = Get-Command makensis.exe -CommandType Application -ErrorAction SilentlyContinue
    if ($Compiler) {
        $MakeNsisPath = $Compiler.Source
    }
    else {
        $MakeNsisPath = @(${env:ProgramFiles(x86)}, $env:ProgramFiles) |
            Where-Object { $_ } |
            ForEach-Object { Join-Path $_ "NSIS\makensis.exe" } |
            Where-Object { Test-Path -LiteralPath $_ -PathType Leaf } |
            Select-Object -First 1
    }
}
if (-not $MakeNsisPath -or -not (Test-Path -LiteralPath $MakeNsisPath -PathType Leaf)) {
    throw "NSIS 3 is required. Install it or pass -MakeNsisPath with the path to makensis.exe."
}
$MakeNsisPath = (Resolve-Path -LiteralPath $MakeNsisPath).ProviderPath
if ($AppExe) {
    $AppExe = (Resolve-Path -LiteralPath $AppExe).ProviderPath
}

foreach ($Dependency in @("mihomo.exe", "WinDivert.dll", "WinDivert64.sys")) {
    if (-not (Test-Path -LiteralPath (Join-Path $RuntimeDir $Dependency) -PathType Leaf)) {
        throw "Missing $Dependency. Run scripts\fetch-deps.ps1 first."
    }
}

New-Item -ItemType Directory -Force -Path $OutDir | Out-Null
$BuildId = [Guid]::NewGuid().ToString("N")
$StagedAppName = "Airlock-package-$BuildId.exe"
$StagedApp = Join-Path $OutDir $StagedAppName
$StagedSetup = Join-Path $OutDir "Airlock-setup-$BuildId.exe"
$Setup = Join-Path $OutDir "Airlock-$Version-windows-x64-setup.exe"
$PreviousCGO = $env:CGO_ENABLED

Push-Location $RepoRoot
try {
    if (-not $AppExe) {
        $env:CGO_ENABLED = "0"
        & wails build -platform windows/amd64 -o $StagedAppName
        if ($LASTEXITCODE -ne 0) {
            throw "Wails build failed with exit code $LASTEXITCODE."
        }
        $AppExe = $StagedApp
    }
    $AppExe = (Resolve-Path -LiteralPath $AppExe).ProviderPath
    $Binary = [Diagnostics.FileVersionInfo]::GetVersionInfo($AppExe)
    if ($Binary.ProductName -ne "Airlock" -or $Binary.ProductVersion -ne $Version) {
        throw "The application executable must be Airlock $Version."
    }

    $CompilerArgs = @(
        "/INPUTCHARSET", "UTF8",
        "/DVERSION=$Version",
        "/DAPP_BINARY=$AppExe",
        "/DRUNTIME_DIR=$RuntimeDir",
        "/DSETUP_OUTPUT=$StagedSetup",
        $InstallerScript
    )
    & $MakeNsisPath @CompilerArgs
    if ($LASTEXITCODE -ne 0 -or -not (Test-Path -LiteralPath $StagedSetup -PathType Leaf)) {
        throw "NSIS did not produce a valid installer (exit code $LASTEXITCODE)."
    }

    Move-Item -LiteralPath $StagedSetup -Destination $Setup -Force
    Get-Item -LiteralPath $Setup
    Get-FileHash -LiteralPath $Setup -Algorithm SHA256
}
finally {
    $env:CGO_ENABLED = $PreviousCGO
    Pop-Location
    foreach ($StagedFile in @($StagedApp, $StagedSetup)) {
        if (Test-Path -LiteralPath $StagedFile -PathType Leaf) {
            Remove-Item -LiteralPath $StagedFile -Force
        }
    }
}

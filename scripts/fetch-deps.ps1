param(
    [switch]$Force
)

$ErrorActionPreference = "Stop"

# Pinned official dependency versions and SHA-256 digests (no floating latest tags)
$MihomoVersion = "v1.19.34"
$MihomoZipName = "mihomo-windows-amd64-$MihomoVersion.zip"
$MihomoUrl = "https://github.com/MetaCubeX/mihomo/releases/download/$MihomoVersion/$MihomoZipName"
$MihomoSha256 = "f6b855de8722781caea62686f0301f89625fc558d48c1103ffdd98dad7f7f488"

$WinDivertTag = "v2.2.2"
$WinDivertVersion = "2.2.2-A"
$WinDivertZipName = "WinDivert-$WinDivertVersion.zip"
$WinDivertUrl = "https://github.com/basil00/WinDivert/releases/download/$WinDivertTag/$WinDivertZipName"
$WinDivertSha256 = "63cb41763bb4b20f600b6de04e991a9c2be73279e317d4d82f237b150c5f3f15"

$RepoRoot = Split-Path -Parent $PSScriptRoot
$BinDir = Join-Path $RepoRoot "assets\bin"
New-Item -ItemType Directory -Force -Path $BinDir | Out-Null

$TargetMihomo = Join-Path $BinDir "mihomo.exe"
$TargetDll = Join-Path $BinDir "WinDivert.dll"
$TargetSys = Join-Path $BinDir "WinDivert64.sys"

if (-not $Force -and (Test-Path $TargetMihomo) -and (Test-Path $TargetDll) -and (Test-Path $TargetSys)) {
    Write-Host "All dependencies already exist in $BinDir. Use -Force to re-download." -ForegroundColor Green
    exit 0
}

# Use workspace-local temp dir so a single project exclusion covers download + extraction
$TmpRoot = Join-Path $RepoRoot ".tmp-deps"
$TempDir = Join-Path $TmpRoot ("run-" + [System.Guid]::NewGuid().ToString("N"))
New-Item -ItemType Directory -Force -Path $TempDir | Out-Null

function Invoke-VerifiedDownload {
    param(
        [string]$Url,
        [string]$OutFile,
        [string]$ExpectedSha256
    )

    Write-Host "Downloading $Url ..." -ForegroundColor Cyan
    [Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls12
    Invoke-WebRequest -Uri $Url -OutFile $OutFile -UseBasicParsing

    try {
        $actual = (Get-FileHash -Path $OutFile -Algorithm SHA256).Hash.ToLowerInvariant()
    }
    catch {
        $msg = $_.Exception.Message
        if ($msg -match "virus|potentially unwanted") {
            throw @"
Windows Defender / AV blocked the downloaded file: $OutFile
WinDivert is a kernel packet-interception driver and is often flagged as PUA/HackTool.
Please do one of the following and retry:
  1. Add an exclusion folder in Windows Security -> Virus & threat protection -> Exclusions: $RepoRoot
     Then re-run: powershell -ExecutionPolicy Bypass -File scripts\fetch-deps.ps1
  2. Or allow the file in Protection History and place x64\WinDivert.dll and x64\WinDivert64.sys into $BinDir
Original error: $msg
"@
        }
        throw
    }

    $expected = $ExpectedSha256.ToLowerInvariant()
    if ($actual -ne $expected) {
        Remove-Item -Path $OutFile -Force -ErrorAction SilentlyContinue
        throw "SHA256 mismatch for ${OutFile}: expected $expected, got $actual"
    }
    Write-Host "SHA256 verified: $actual" -ForegroundColor Green
}

try {
    # 1. Fetch and extract mihomo
    $MihomoZip = Join-Path $TempDir $MihomoZipName
    $MihomoExtract = Join-Path $TempDir "mihomo"
    Invoke-VerifiedDownload -Url $MihomoUrl -OutFile $MihomoZip -ExpectedSha256 $MihomoSha256
    Expand-Archive -Path $MihomoZip -DestinationPath $MihomoExtract -Force

    $MihomoExe = Get-ChildItem -Path $MihomoExtract -Filter "mihomo*.exe" -Recurse | Select-Object -First 1
    if (-not $MihomoExe) {
        throw "Could not locate mihomo*.exe inside $MihomoZipName"
    }
    # 2. Fetch and extract WinDivert 2.2 (x64)
    $WinDivertZip = Join-Path $TempDir $WinDivertZipName
    $WinDivertExtract = Join-Path $TempDir "windivert"
    Invoke-VerifiedDownload -Url $WinDivertUrl -OutFile $WinDivertZip -ExpectedSha256 $WinDivertSha256
    Expand-Archive -Path $WinDivertZip -DestinationPath $WinDivertExtract -Force

    $DllFile = Get-ChildItem -Path $WinDivertExtract -Filter "WinDivert.dll" -Recurse |
        Where-Object { $_.FullName -match "\\x64\\" } | Select-Object -First 1
    $SysFile = Get-ChildItem -Path $WinDivertExtract -Filter "WinDivert64.sys" -Recurse |
        Where-Object { $_.FullName -match "\\x64\\" } | Select-Object -First 1

    if (-not $DllFile -or -not $SysFile) {
        throw "Could not locate x64\WinDivert.dll or x64\WinDivert64.sys inside $WinDivertZipName"
    }
    Copy-Item -Path $MihomoExe.FullName -Destination $TargetMihomo -Force
    Copy-Item -Path $DllFile.FullName -Destination $TargetDll -Force
    Copy-Item -Path $SysFile.FullName -Destination $TargetSys -Force

    Write-Host "`nReady dependencies in ${BinDir}:" -ForegroundColor Green
    foreach ($f in @($TargetMihomo, $TargetDll, $TargetSys)) {
        $info = Get-Item $f
        $hash = (Get-FileHash -Path $f -Algorithm SHA256).Hash.ToLowerInvariant()
        Write-Host ("  {0,-18} {1,10} bytes  sha256:{2}" -f $info.Name, $info.Length, $hash)
    }
}
finally {
    $resolvedRoot = (Resolve-Path -LiteralPath $TmpRoot).ProviderPath
    $resolvedRun = (Resolve-Path -LiteralPath $TempDir -ErrorAction SilentlyContinue).ProviderPath
    if ($resolvedRun -and [System.IO.Path]::GetDirectoryName($resolvedRun) -eq $resolvedRoot) {
        Remove-Item -LiteralPath $resolvedRun -Recurse -Force -ErrorAction SilentlyContinue
    }
}

$ErrorActionPreference = "Stop"

# Build the keymgr CLI, put it on the user PATH folder, and install the
# agent skill. Run from anywhere:  .\scripts\install.ps1

$root = Split-Path -Parent $PSScriptRoot
$bin = Join-Path $env:USERPROFILE ".local\bin"
New-Item -ItemType Directory -Force -Path $bin | Out-Null

Push-Location $root
try {
    go build -trimpath -o (Join-Path $bin "keymgr.exe") .\cmd\keymgr
} finally {
    Pop-Location
}

& (Join-Path $bin "keymgr.exe") skill install

Write-Host ""
Write-Host "keymgr CLI installed: $bin\keymgr.exe"
Write-Host "If 'keymgr' is not found, add this folder to PATH: $bin"
Write-Host "Build the desktop app with: go tool mygo build"

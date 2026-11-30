$ErrorActionPreference = 'Stop'
Push-Location $PSScriptRoot
try {
    $sidecar = Join-Path $PSScriptRoot '..\pi-sidecar'
    Push-Location $sidecar
    try {
        if (-not (Test-Path (Join-Path $sidecar 'node_modules'))) {
            npm install
            if ($LASTEXITCODE -ne 0) { throw 'Failed to install pi-sidecar dependencies' }
        }
        npm run build
        if ($LASTEXITCODE -ne 0) { throw 'Failed to build pi-sidecar' }
    } finally { Pop-Location }

    $output = Join-Path $PSScriptRoot '../../output/native'
    New-Item -ItemType Directory -Force $output | Out-Null
    $env:CGO_ENABLED = '0'
    go build -trimpath -ldflags '-s -w -H=windowsgui' -o (Join-Path $output 'PiDesktop.exe') .
    if ($LASTEXITCODE -ne 0) { throw 'Pi Desktop build failed' }
} finally { Pop-Location }

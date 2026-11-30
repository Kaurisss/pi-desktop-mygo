$ErrorActionPreference = 'Stop'
Push-Location $PSScriptRoot
try {
    $sidecar = Join-Path $PSScriptRoot '..\pi-sidecar'
    $distEntry = Join-Path $sidecar 'dist\index.js'
    if (-not (Test-Path $distEntry)) {
        Push-Location $sidecar
        try {
            if (-not (Test-Path (Join-Path $sidecar 'node_modules'))) {
                npm install
                if ($LASTEXITCODE -ne 0) { throw 'Failed to install pi-sidecar dependencies' }
            }
            npm run build
            if ($LASTEXITCODE -ne 0) { throw 'Failed to build pi-sidecar' }
        } finally { Pop-Location }
    }
    go run .
    if ($LASTEXITCODE -ne 0) { throw 'Pi Desktop exited with an error' }
} finally { Pop-Location }

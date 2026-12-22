param([switch]$SkipWeb)

$ErrorActionPreference = 'Stop'
$root = $PSScriptRoot

if (-not $SkipWeb) {
    $web = Join-Path $root 'web'
    $nodeModules = Join-Path $web 'node_modules'
    Push-Location $web
    try {
        if (-not (Test-Path -LiteralPath $nodeModules)) {
            npm ci
            if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
        }
        npm run build
        if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
    } finally {
        Pop-Location
    }
}

$version = if ($env:VERSION) { $env:VERSION } else { 'dev' }
$outDir = Join-Path $root 'artifacts'
New-Item -ItemType Directory -Force -Path $outDir | Out-Null
Push-Location $root
try {
    go build -tags webui -trimpath `
        -ldflags "-s -w -X github.com/515xmmxl/ProtoMock/internal/version.Version=$version" `
        -o (Join-Path $outDir 'protomock.exe') ./cmd/protomock
    exit $LASTEXITCODE
} finally {
    Pop-Location
}

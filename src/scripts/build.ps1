param([string]$Version = '0.1.0-beta.local')
$ErrorActionPreference = 'Stop'
$sourceRoot = Split-Path $PSScriptRoot -Parent
$env:CI = 'true'
Push-Location (Join-Path $sourceRoot 'web')
try {
    pnpm install --frozen-lockfile
    if ($LASTEXITCODE -ne 0) { throw '前端依赖安装失败' }
    pnpm run format:check
    if ($LASTEXITCODE -ne 0) { throw '前端格式检查失败' }
    pnpm run build
    if ($LASTEXITCODE -ne 0) { throw '前端构建失败' }
} finally { Pop-Location }
$embedPath = [IO.Path]::GetFullPath((Join-Path $sourceRoot 'internal/webembed/dist'))
$expectedPath = [IO.Path]::GetFullPath((Join-Path $sourceRoot 'internal/webembed/dist'))
if ($embedPath -ne $expectedPath -or -not $embedPath.StartsWith($sourceRoot + [IO.Path]::DirectorySeparatorChar)) {
    throw '构建目标目录检查失败'
}
if (Test-Path -LiteralPath $embedPath) { Remove-Item -LiteralPath $embedPath -Recurse -Force }
New-Item -ItemType Directory -Path $embedPath -Force | Out-Null
Copy-Item -Path (Join-Path $sourceRoot 'web/dist/*') -Destination $embedPath -Recurse
Push-Location $sourceRoot
try {
    $env:CGO_ENABLED = '0'
    $env:GOOS = 'linux'
    go vet ./...
    if ($LASTEXITCODE -ne 0) { throw 'Linux 静态检查失败' }
    foreach ($targetArchitecture in @('amd64', 'arm64')) {
        $env:GOARCH = $targetArchitecture
        go build -trimpath -ldflags "-s -w -X main.version=$Version" -o "bin/easy-deploy_linux_$targetArchitecture" ./cmd/easy-deploy
        if ($LASTEXITCODE -ne 0) { throw "Linux $targetArchitecture 编译失败" }
    }
} finally { Pop-Location }
Write-Host '构建完成：src/bin/easy-deploy_linux_amd64 和 easy-deploy_linux_arm64（仅 Linux 运行）'

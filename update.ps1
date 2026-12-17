$ErrorActionPreference = 'Stop'

Write-Host '最新のコードを取得しています...'
& git -C $PSScriptRoot pull --ff-only
if ($LASTEXITCODE -ne 0) {
    throw "git pull に失敗しました (終了コード: $LASTEXITCODE)。"
}

& (Join-Path $PSScriptRoot 'install.ps1')

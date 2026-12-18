$ErrorActionPreference = 'Stop'

# 配布用 zip（slide-remote-dist.zip）を作る。友達に渡す用で、Go が無くてもインストールできる。
$root = $PSScriptRoot
$stage = Join-Path $env:TEMP ("slide-remote-dist-" + [guid]::NewGuid().ToString('N'))
$pkg = Join-Path $stage 'slide-remote'
$zip = Join-Path $root 'slide-remote-dist.zip'

try {
    New-Item -ItemType Directory -Path $pkg -Force | Out-Null

    Write-Host 'ビルドしています...'
    Push-Location -LiteralPath $root
    try {
        $env:GOOS = 'windows'; $env:GOARCH = 'amd64'
        & go build -trimpath -ldflags '-H=windowsgui -s -w' -o (Join-Path $pkg 'slide-remote.exe') ./cmd/slide-remote
        if ($LASTEXITCODE -ne 0) { throw "ビルドに失敗しました (終了コード: $LASTEXITCODE)" }
    } finally {
        Pop-Location
    }

    Copy-Item -LiteralPath (Join-Path $root 'install.cmd') -Destination $pkg
    Copy-Item -LiteralPath (Join-Path $root 'install.ps1') -Destination $pkg
    Copy-Item -LiteralPath (Join-Path $root 'extension') -Destination (Join-Path $pkg 'extension') -Recurse
    $guide = Join-Path $root 'docs\使い方.pdf'
    if (Test-Path -LiteralPath $guide) {
        Copy-Item -LiteralPath $guide -Destination $pkg
    } else {
        Write-Warning "使い方の PDF が見つかりません ($guide)。PDF なしの zip を作ります。"
    }

    if (Test-Path -LiteralPath $zip) { Remove-Item -LiteralPath $zip -Force }
    Compress-Archive -Path $pkg -DestinationPath $zip
    Write-Host "作成しました: $zip"
} finally {
    if (Test-Path -LiteralPath $stage) { Remove-Item -LiteralPath $stage -Recurse -Force -ErrorAction SilentlyContinue }
}

$ErrorActionPreference = 'Stop'

function Get-RunningTargetProcesses {
    param([string]$TargetPath)
    $full = [System.IO.Path]::GetFullPath($TargetPath)
    Get-Process -Name 'slide-remote' -ErrorAction SilentlyContinue | Where-Object {
        try {
            $_.Path -and ([System.IO.Path]::GetFullPath($_.Path) -ieq $full)
        } catch {
            $false
        }
    }
}

$installDir = Join-Path $env:LOCALAPPDATA 'Programs\slide-remote'
$installExe = Join-Path $installDir 'slide-remote.exe'
$oldExe = "$installExe.old"
$tmpExe = Join-Path $env:TEMP ("slide-remote-build-" + [guid]::NewGuid().ToString('N') + '.exe')

try {
    $bundledExe = Join-Path $PSScriptRoot 'slide-remote.exe'
    if (Test-Path -LiteralPath $bundledExe) {
        # 配布用 zip: ビルド済みの exe を使う（Go は不要）。
        Write-Host '同梱の slide-remote.exe を使います...'
        Copy-Item -LiteralPath $bundledExe -Destination $tmpExe -Force
    } else {
        Write-Host 'slide-remote をビルドしています...'
        Push-Location -LiteralPath $PSScriptRoot
        try {
            & go build -ldflags '-H=windowsgui' -o $tmpExe ./cmd/slide-remote
            if ($LASTEXITCODE -ne 0) {
                throw "ビルドに失敗しました (終了コード: $LASTEXITCODE)。インストール先は変更していません。"
            }
        } finally {
            Pop-Location
        }
    }

    Write-Host '起動中の slide-remote に終了を依頼しています...'
    Start-Process -FilePath $tmpExe -ArgumentList '-quit' -Wait

    # 別の場所から起動したトレイ版も終了するまで待つ（端末表示版は -quit では終わらない）。
    $deadline = [DateTime]::UtcNow.AddSeconds(10)
    while ((Get-Process -Name 'slide-remote' -ErrorAction SilentlyContinue) -and [DateTime]::UtcNow -lt $deadline) {
        Start-Sleep -Milliseconds 200
    }
    if ((Test-Path -LiteralPath $installExe) -and @(Get-RunningTargetProcesses -TargetPath $installExe).Count -gt 0) {
        throw '起動中の slide-remote が 10 秒以内に終了しませんでした。手動で終了してからやり直してください。'
    }

    $fullInstallExe = [System.IO.Path]::GetFullPath($installExe)
    $otherProcesses = @(Get-Process -Name 'slide-remote' -ErrorAction SilentlyContinue | Where-Object {
        try {
            -not $_.Path -or ([System.IO.Path]::GetFullPath($_.Path) -ine $fullInstallExe)
        } catch {
            $true
        }
    })
    foreach ($p in $otherProcesses) {
        $pPath = try { if ($p.Path) { $p.Path } else { '(パス不明)' } } catch { '(パス不明)' }
        Write-Warning "別の場所の slide-remote が起動しています (PID: $($p.Id), パス: $pPath)。手動で終了してください（ポートが使えず起動に失敗します）"
    }

    New-Item -ItemType Directory -Path $installDir -Force | Out-Null

    if (Test-Path -LiteralPath $oldExe) {
        Remove-Item -LiteralPath $oldExe -Force -ErrorAction SilentlyContinue
    }
    if (Test-Path -LiteralPath $installExe) {
        Move-Item -LiteralPath $installExe -Destination $oldExe -Force
    }

    try {
        Move-Item -LiteralPath $tmpExe -Destination $installExe -Force
    } catch {
        if (-not (Test-Path -LiteralPath $installExe) -and (Test-Path -LiteralPath $oldExe)) {
            Move-Item -LiteralPath $oldExe -Destination $installExe -Force -ErrorAction SilentlyContinue
        }
        throw
    }

    if (Test-Path -LiteralPath $oldExe) {
        Remove-Item -LiteralPath $oldExe -Force -ErrorAction SilentlyContinue
    }

    # 配布用 zip: Chrome 拡張を、zip を消しても残る場所へ置く。
    $bundledExt = Join-Path $PSScriptRoot 'extension'
    $extDir = Join-Path $installDir 'extension'
    $sameDir = [System.IO.Path]::GetFullPath($bundledExt).TrimEnd('\') -ieq [System.IO.Path]::GetFullPath($extDir).TrimEnd('\')
    if ((Test-Path -LiteralPath $bundledExe) -and (Test-Path -LiteralPath $bundledExt) -and -not $sameDir) {
        if (Test-Path -LiteralPath $extDir) {
            Remove-Item -LiteralPath $extDir -Recurse -Force
        }
        Copy-Item -LiteralPath $bundledExt -Destination $extDir -Recurse -Force
        Write-Host "Chrome 拡張を配置しました: $extDir"
    }

    Write-Host 'スタートメニューにショートカットを作成しています...'
    $startMenuDir = Join-Path $env:APPDATA 'Microsoft\Windows\Start Menu\Programs'
    $shortcutPath = Join-Path $startMenuDir 'slide-remote.lnk'
    $shell = New-Object -ComObject WScript.Shell
    $shortcut = $shell.CreateShortcut($shortcutPath)
    $shortcut.TargetPath = $installExe
    $shortcut.WorkingDirectory = $installDir
    $shortcut.Description = 'slide-remote'
    $shortcut.Save()

    Write-Host 'slide-remote を起動しています...'
    $proc = Start-Process -FilePath $installExe -WorkingDirectory $installDir -PassThru
    Start-Sleep -Seconds 3
    $proc.Refresh()
    if ($proc.HasExited) {
        Write-Warning "slide-remote が起動直後に終了しました (終了コード: $($proc.ExitCode))。ログを確認してください。"
    } else {
        Write-Host "インストールが完了しました: $installExe"
    }
} finally {
    if (Test-Path -LiteralPath $tmpExe) {
        Remove-Item -LiteralPath $tmpExe -Force -ErrorAction SilentlyContinue
    }
}

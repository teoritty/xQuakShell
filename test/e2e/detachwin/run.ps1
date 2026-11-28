# UI end-to-end for detached windows (ADR-024), Windows only. Usage, from the repository root:
#
#     powershell -ExecutionPolicy Bypass -File test/e2e/detachwin/run.ps1
#
# What it does, and why each step is shaped the way it is:
#   - Builds from `git archive HEAD` in %TEMP%, never in the repository: build/bin/data next to a
#     repository build is a developer's real vault, and a scenario that creates and locks vaults
#     must not touch it. Uncommitted changes are therefore NOT tested - commit first.
#   - Wails gives an application no way to add WebView2 browser arguments, so the scenarios reach
#     the webviews over CDP through a patched copy of go-webview2 (patch-gowv2.mjs), wired with
#     `go mod edit -replace` in the temporary tree only. The patch gives a detached window its own
#     CDP port and profile: two processes may share a WebView2 profile only with identical browser
#     arguments, which two different debugging ports are not.
#   - Drives the real UI with playwright-core, and real mouse drags through win.ps1, against a
#     local SSH server (sshd/, built with -tags e2e_ui) that echoes input and serves SFTP.
$ErrorActionPreference = 'Stop'
$repo = (git rev-parse --show-toplevel)
$here = Join-Path $repo 'test/e2e/detachwin'
$work = Join-Path $env:TEMP 'xqs-e2e-detachwin'
$src = Join-Path $work 'src'
$run = Join-Path $work 'run'

Get-Process xqs-e2e, e2esshd -ErrorAction SilentlyContinue | Stop-Process -Force
if (Test-Path "$src\frontend\node_modules") { cmd /c rmdir "$src\frontend\node_modules" }
Remove-Item $work -Recurse -Force -ErrorAction SilentlyContinue
New-Item -ItemType Directory $src, $run | Out-Null

# The tree under test, with node_modules borrowed through a junction (removed with rmdir, which
# does not follow it).
# Through a file: Windows PowerShell re-encodes a binary pipeline and tar then refuses the stream.
git -C $repo archive --format=tar -o "$work\src.tar" HEAD
tar -xf "$work\src.tar" -C $src
New-Item -ItemType Junction -Path "$src\frontend\node_modules" -Target "$repo\frontend\node_modules" | Out-Null

# The patched webview2, from the module cache at the version go.mod requires.
Push-Location $src
$wv = (go list -m -f '{{.Dir}}' github.com/wailsapp/go-webview2)
Copy-Item $wv "$work\gowv2" -Recurse
# The module cache is read-only, and so is everything copied out of it.
Get-ChildItem "$work\gowv2" -Recurse -File | ForEach-Object { $_.IsReadOnly = $false }
node "$here\patch-gowv2.mjs" "$work\gowv2\pkg\edge\chromium.go"
if ($LASTEXITCODE -ne 0) { throw 'go-webview2 could not be patched' }
go mod edit "-replace=github.com/wailsapp/go-webview2=$work\gowv2"

# Frontend first: `wails build -s` embeds whatever frontend/dist holds.
Push-Location frontend; npm run build | Out-Null; Pop-Location
wails build -s -skipbindings -o xqs-e2e.exe | Out-Null
go build -tags e2e_ui -o "$run\e2esshd.exe" ./test/e2e/detachwin/sshd
Pop-Location
Copy-Item "$src\build\bin\xqs-e2e.exe" $run

Push-Location $work
npm init -y | Out-Null
npm install --no-save playwright-core | Out-Null
Pop-Location
$env:NODE_PATH = "$work\node_modules"
$env:XQS_E2E_CDP_PORT = '19231'
$env:XQS_E2E_CHILD_CDP_PORT = '19232'

function Start-App {
  Get-Process xqs-e2e -ErrorAction SilentlyContinue | Stop-Process -Force
  Start-Sleep -Milliseconds 800
  Remove-Item "$run\data", "$run\wv", "$run\wv-child" -Recurse -Force -ErrorAction SilentlyContinue
  $env:XQS_E2E_WEBVIEW_DIR = "$run\wv"
  return Start-Process "$run\xqs-e2e.exe" -PassThru
}

$failed = 0
$null = Start-App
node "$here\local.e2e.cjs" 19231 19232 $run
if ($LASTEXITCODE -ne 0) { $failed++ }

$sshd = Start-Process "$run\e2esshd.exe" -ArgumentList '2223' -WorkingDirectory $run -PassThru -WindowStyle Hidden
$app = Start-App
Start-Sleep -Seconds 3
node "$here\ssh.e2e.cjs" 19231 19232 $app.Id 2223
if ($LASTEXITCODE -ne 0) { $failed++ }

Get-Process xqs-e2e -ErrorAction SilentlyContinue | Stop-Process -Force
Stop-Process -Id $sshd.Id -Force -ErrorAction SilentlyContinue
cmd /c rmdir "$src\frontend\node_modules"
if ($failed) { Write-Error "$failed detached-window e2e scenario(s) failed" }
Write-Host 'detached-window e2e: all scenarios passed'

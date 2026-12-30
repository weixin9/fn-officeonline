$ErrorActionPreference = "Stop"
$Root = Split-Path -Parent (Split-Path -Parent $MyInvocation.MyCommand.Path)
$Fpk = Join-Path $Root "fpk"
$Dist = Join-Path $Root "dist"
$RelayDist = Join-Path $Root "relay-dist"
$Fnpack = Join-Path $Root "tools\fnpack.exe"

New-Item -ItemType Directory -Force -Path $Dist, $RelayDist, (Join-Path $Fpk "app\bin"), (Join-Path $Fpk "app\ui\images") | Out-Null

$py = Get-Command py -ErrorAction SilentlyContinue
$pyOk = $false
if ($py) { try { & py -3 (Join-Path $Root "scripts\write_cmd.py"); $pyOk = ($LASTEXITCODE -eq 0) } catch { $pyOk = $false } }
if (-not $pyOk) { Write-Warning "python unavailable, skip write_cmd.py and use existing fpk\cmd scripts" }

Copy-Item (Join-Path $Root "assets\ICON.PNG") (Join-Path $Fpk "ICON.PNG") -Force
Copy-Item (Join-Path $Root "assets\ICON_256.PNG") (Join-Path $Fpk "ICON_256.PNG") -Force
Copy-Item (Join-Path $Root "assets\icon_64.png") (Join-Path $Fpk "app\ui\images\icon_64.png") -Force
Copy-Item (Join-Path $Root "assets\icon_256.png") (Join-Path $Fpk "app\ui\images\icon_256.png") -Force

$env:CGO_ENABLED = "0"
$env:GOOS = "linux"

$env:GOARCH = "amd64"
go build -trimpath -ldflags "-s -w" -o (Join-Path $Fpk "app\bin\officeonline-linux-amd64") (Join-Path $Root "cmd\officeonline")
go build -trimpath -ldflags "-s -w" -o (Join-Path $RelayDist "officeonline-relay-linux-amd64") (Join-Path $Root "cmd\relay")

$env:GOARCH = "arm64"
go build -trimpath -ldflags "-s -w" -o (Join-Path $Fpk "app\bin\officeonline-linux-arm64") (Join-Path $Root "cmd\officeonline")
go build -trimpath -ldflags "-s -w" -o (Join-Path $RelayDist "officeonline-relay-linux-arm64") (Join-Path $Root "cmd\relay")

Remove-Item Env:GOOS
Remove-Item Env:GOARCH

$Utf8NoBom = New-Object System.Text.UTF8Encoding($false)
Get-ChildItem (Join-Path $Fpk "cmd") -File | ForEach-Object {
    $txt = [System.IO.File]::ReadAllText($_.FullName, $Utf8NoBom) -replace "`r`n", "`n"
    [System.IO.File]::WriteAllBytes($_.FullName, $Utf8NoBom.GetBytes($txt))
}
$manifestPath = Join-Path $Fpk "manifest"
$mText = [System.IO.File]::ReadAllText($manifestPath, $Utf8NoBom) -replace "`r`n", "`n"
[System.IO.File]::WriteAllBytes($manifestPath, $Utf8NoBom.GetBytes($mText))
$appVersion = "1.0.1"
foreach ($line in ($mText -split "`n")) {
    if ($line -match '^\s*version\s*=\s*(.+)$') { $appVersion = $Matches[1].Trim() }
}

Push-Location $Fpk
try {
    & $Fnpack build --nosign --directory .
    if ($LASTEXITCODE -ne 0) { throw "fnpack build failed" }
    $built = Join-Path $Fpk "officeonline.fpk"
    Copy-Item $built (Join-Path $Dist "officeonline.fpk") -Force
    Copy-Item $built (Join-Path $Dist "officeonline-$appVersion.fpk") -Force
    Copy-Item $built (Join-Path $Root "officeonline.fpk") -Force
} finally {
    Pop-Location
}

Copy-Item (Join-Path $Root "relay\README.md") (Join-Path $RelayDist "README.md") -Force

Get-ChildItem $Dist, $RelayDist | Format-Table Name, Length, LastWriteTime -AutoSize

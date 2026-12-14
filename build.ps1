[CmdletBinding()]
param([switch]$Public, [switch]$Clean)
$ErrorActionPreference = 'Stop'
Set-Location -LiteralPath $PSScriptRoot
$go = Get-Command go -ErrorAction SilentlyContinue
if (-not $go) {
    $env:PATH = (Join-Path $env:ProgramFiles 'Go/bin') + ';' + $env:PATH
    $go = Get-Command go -ErrorAction Stop
}
$config = Get-Content -Raw -LiteralPath mygo.json | ConvertFrom-Json
$label = "$($config.name)-v$($config.version)"
$timer = [Diagnostics.Stopwatch]::StartNew()
$env:GOFLAGS = '-mod=readonly -trimpath "-ldflags=-s -w" -buildvcs=false'
Remove-Item Env:MYGO_LDFLAGS,Env:MYGO_INSPECTOR -ErrorAction SilentlyContinue
if ($Public) {
    $root = Join-Path $PSScriptRoot 'dist'
    $work = Join-Path $PSScriptRoot 'build'
} else {
    $root = Join-Path $PSScriptRoot '.local/dist'
    $work = Join-Path $PSScriptRoot '.local/build'
    $author = Join-Path $PSScriptRoot '.local/author.txt'
    if (-not [IO.File]::Exists($author)) { throw "Create .local/author.txt (one UTF-8 line, or blank), then run 'pwsh -NoProfile -File .\build.ps1'." }
    $encoding = [Text.UTF8Encoding]::new($false,$true)
    try { $line = $encoding.GetString([IO.File]::ReadAllBytes($author)).TrimStart([char]0xfeff) } catch { throw 'Invalid UTF-8 in .local/author.txt.' }
    $line = [regex]::Replace($line,'(?:\r\n|\n|\r)\z','')
    if (-not [string]::IsNullOrWhiteSpace($line) -and $line -match '[\p{Cc}\p{Zl}\p{Zp}]') { throw 'Use one UTF-8 line without control characters in .local/author.txt.' }
    $env:GOFLAGS += ' -tags=psxt_local'
}
$stage = Join-Path $work ([Guid]::NewGuid().ToString('N'))
$null = New-Item -ItemType Directory -Path $stage -Force
$dest = Join-Path $root $label
try {
    $tmp = Join-Path $stage 'tmp'
    $null = New-Item -ItemType Directory -Path $tmp
    $env:TMP = $tmp; $env:TEMP = $tmp
    $env:GOCACHE = Join-Path $work 'go-cache'
    $env:GOCACHEPROG = ''
    Write-Host "[1/3] Go cache: $env:GOCACHE"
    if ($Clean) {
        & go clean -cache
        if ($LASTEXITCODE -ne 0) { throw 'Cannot clear project build cache.' }
    }
    Write-Host "[2/3] Building $label for Windows x64"
    $compile = [Diagnostics.Stopwatch]::StartNew()
    & go tool mygo build -platform windows/amd64 -skip-installer -o $stage
    if ($LASTEXITCODE -ne 0) { throw 'MyGo build failed.' }
    Write-Host ('[3/3] Checking package after {0:N2}s of compilation' -f $compile.Elapsed.TotalSeconds)
    $pkg = Join-Path $stage 'windows-amd64'
    $binary = "$($config.name).exe"
    $exe = Join-Path $pkg $binary
    if (-not [IO.File]::Exists($exe)) { throw "Missing MyGo output: $exe" }
    if ((Get-Item -LiteralPath $exe).Length -eq 0) { throw "Empty MyGo output: $exe" }
    $entries = @(Get-ChildItem -LiteralPath $pkg -Force)
    if (@($entries | Where-Object { $_.PSIsContainer -or $_.Name -notin @($binary,'.mygo-files') }).Count) { throw 'Unexpected MyGo package contents; do not discard potential runtime dependencies.' }
    $delivery = Join-Path $stage 'delivery'
    $null = New-Item -ItemType Directory -Path $delivery
    [IO.File]::Move($exe,(Join-Path $delivery "$label.exe"))
    $null = New-Item -ItemType Directory -Path $root -Force
    $old = Join-Path $stage 'previous'
    if (Test-Path -LiteralPath $dest) {
        if ((Get-Item -LiteralPath $dest -Force).Attributes -band [IO.FileAttributes]::ReparsePoint) { throw "Unexpected link at $dest" }
        foreach ($item in Get-ChildItem -LiteralPath $dest -Recurse -Force) {
            $rel = [IO.Path]::GetRelativePath($dest,$item.FullName)
            if (($item.Attributes -band [IO.FileAttributes]::ReparsePoint) -or $item.PSIsContainer -or $rel -cne "$label.exe") { throw "Unexpected item in output; move it first: $rel" }
        }
        [IO.Directory]::Move($dest,$old)
    }
    try { [IO.Directory]::Move($delivery,$dest) } catch { if ([IO.Directory]::Exists($old)) { [IO.Directory]::Move($old,$dest) }; throw }
    Write-Host (Join-Path $dest "$label.exe")
} finally {
    if ((Test-Path -LiteralPath (Join-Path $stage 'previous')) -and -not (Test-Path -LiteralPath $dest)) { Write-Warning "Previous build retained in $stage" }
    elseif (Test-Path -LiteralPath $stage) { Remove-Item -LiteralPath $stage -Recurse -Force }
    Write-Host ('Total elapsed: {0:N2}s' -f $timer.Elapsed.TotalSeconds)
}

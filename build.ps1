[CmdletBinding()]
param([switch]$Public, [switch]$Plain)
$ErrorActionPreference = 'Stop'
Set-Location -LiteralPath $PSScriptRoot
$go = Get-Command go -ErrorAction SilentlyContinue
if (-not $go) {
    $env:PATH = (Join-Path $env:ProgramFiles 'Go/bin') + ';' + $env:PATH
    $go = Get-Command go -ErrorAction Stop
}
$config = Get-Content -Raw -LiteralPath mygo.json | ConvertFrom-Json
$label = "$($config.name)-v$($config.version)"
if ($Plain) { $label += '-plain' }
$env:GOFLAGS = '-mod=readonly -p=4 -trimpath -buildvcs=false'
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
    if (-not $Public) {
        $env:GOCACHE = Join-Path $stage 'go-cache'
        $env:GOCACHEPROG = ''
    }
    $buildArgs = @('build', '-platform', 'windows/amd64', '-skip-installer', '-o', $stage)
    if ($Plain) {
        & go tool mygo @buildArgs
    } else {
        # MyGo imports its internal packages; give only the staged CLI a matching module prefix.
        $src = & go list -f '{{.Dir}}' github.com/egoist/mygo/cmd/mygo
        if ($LASTEXITCODE -ne 0) { throw 'Cannot locate MyGo CLI.' }
        $cli = Join-Path $stage 'mygo'
        Copy-Item -LiteralPath $src -Destination $cli -Recurse -Force
        $mod = Join-Path $stage 'cli.mod'
        Copy-Item go.mod $mod
        Copy-Item go.sum (Join-Path $stage 'cli.sum')
        & go mod edit '-module=github.com/egoist/mygo/psxtbuild' $mod
        if ($LASTEXITCODE -ne 0) { throw 'Cannot prepare MyGo CLI module.' }

        $proc = Join-Path $cli 'proc.go'
        $code = [IO.File]::ReadAllText($proc)
        $before = 'cmd := goCommandContext(ctx, c.root, env, args...)'
        $after = 'cmd := goCommandContext(ctx, c.root, env, append([]string{"tool", "garble"}, args...)...)'
        if ($code.Split($before, [StringSplitOptions]::None).Length -ne 2) {
            throw 'MyGo build entry changed; review Garble integration.'
        }
        (Get-Item -LiteralPath $proc).IsReadOnly = $false
        [IO.File]::WriteAllText($proc, $code.Replace($before, $after))
        $env:GOGARBLE = 'psxt_cal'
        $env:GARBLE_CACHE = Join-Path $stage 'garble-cache'
        Write-Host "Garble: $env:GOGARBLE (MyGo production build)"
        & go run "-modfile=$mod" $cli @buildArgs
    }
    if ($LASTEXITCODE -ne 0) { throw 'MyGo build failed.' }
    $pkg = Join-Path $stage 'windows-amd64'
    $binary = "$($config.name).exe"
    $entries = @(Get-ChildItem -LiteralPath $pkg -Force)
    if (-not [IO.File]::Exists((Join-Path $pkg $binary)) -or
        @($entries | Where-Object { $_.PSIsContainer -or $_.Name -notin @($binary,'.mygo-files') }).Count) { throw 'Unexpected MyGo package contents; do not discard potential runtime dependencies.' }
    $delivery = Join-Path $stage 'delivery'
    $null = New-Item -ItemType Directory -Path $delivery
    [IO.File]::Move((Join-Path $pkg $binary),(Join-Path $delivery "$label.exe"))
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
}

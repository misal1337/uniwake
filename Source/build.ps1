# Builds Uniwake for Windows, macOS and Linux from this Windows PC, offline:
#   ..\Uniwake.exe                              Windows x64
#   ..\dist\Uniwake-<ver>-macOS.zip             "Uniwake.app", universal (Apple silicon + Intel)
#   ..\dist\uniwake_<ver>_amd64.deb / _arm64.deb Debian, Ubuntu, Mint, Pop!_OS, Raspberry Pi OS ...
#   ..\dist\uniwake-<ver>-linux-<arch>.tar.gz   the bare Linux binary, for other distros
# Everything is pure Go (CGO off), so the Linux binaries are static and run on any distro.
$ErrorActionPreference = 'Stop'
Set-Location $PSScriptRoot
# Go and go-winres: on PATH, or in ~\wcu-tools (this project's own build PC).
$tools = Join-Path $HOME 'wcu-tools'
if (Test-Path "$tools\go\bin") { $env:PATH = "$tools\go\bin;$env:PATH" }
if (Test-Path "$tools\mingit\cmd") { $env:PATH = "$tools\mingit\cmd;$env:PATH" }
$env:GOPROXY = 'off'
$env:GOFLAGS = '-mod=mod'
$env:CGO_ENABLED = '0'
$version = (Get-Content version.txt -Raw).Trim()          # e.g. 1.0
$full = "$version.0"
$root = Split-Path $PSScriptRoot -Parent
$dist = Join-Path $root 'dist'
$obj = Join-Path $PSScriptRoot 'obj'
New-Item -ItemType Directory -Force $dist, $obj | Out-Null

function Invoke-Native([string]$What, [scriptblock]$Cmd) {
    & $Cmd
    if ($LASTEXITCODE -ne 0) { throw "$What failed (exit $LASTEXITCODE)" }
}
function Build([string]$os, [string]$arch, [string]$out, [string]$extra = '') {
    $env:GOOS = $os; $env:GOARCH = $arch
    Invoke-Native "build $os/$arch" { go build -trimpath -ldflags "-s -w -X main.appVersion=$version $extra" -o $out . }
    Remove-Item Env:GOOS, Env:GOARCH
}

Invoke-Native 'vet' { go vet ./... }
Invoke-Native 'icons' { go run ./cmd/mkicon $obj }
Invoke-Native 'mkpkg' { go build -o "$obj\mkpkg.exe" ./cmd/mkpkg }

# Windows: icon, version info and an asInvoker, per-monitor-DPI manifest.
$winres = if (Test-Path "$tools\go-winres.exe") { "$tools\go-winres.exe" } else { 'go-winres' }
Invoke-Native 'resources' { & $winres simply --arch amd64 --out rsrc --icon "$obj\app.ico" --manifest gui --product-name 'Uniwake' --file-description 'Uniwake' --original-filename 'Uniwake.exe' --copyright 'Copyright (c) 2026 misal1337' --product-version $full --file-version $full }
$exe = Join-Path $root 'Uniwake.exe'
$running = Get-Process -ErrorAction SilentlyContinue | Where-Object { $_.Path -eq $exe }
if ($running) { Move-Item $exe "$exe.old-$(Get-Date -Format yyyyMMddHHmmss)" }   # it may be open
try { Build windows amd64 $exe '-H=windowsgui' } finally { Remove-Item rsrc_windows_amd64.syso -ErrorAction SilentlyContinue }

# macOS: one universal app.
Build darwin amd64 "$obj\uniwake-darwin-amd64"
Build darwin arm64 "$obj\uniwake-darwin-arm64"
Invoke-Native 'mac app' { & "$obj\mkpkg.exe" mac "$obj\uniwake-darwin-amd64" "$obj\uniwake-darwin-arm64" $version "$obj\AppIcon.icns" "$dist\Uniwake-$version-macOS.zip" }

# Linux: .deb for Debian-based distros, plus a tarball.
foreach ($arch in 'amd64', 'arm64') {
    $bin = "$obj\linux-$arch\uniwake"
    New-Item -ItemType Directory -Force (Split-Path $bin) | Out-Null
    Build linux $arch $bin
    Invoke-Native "deb $arch" { & "$obj\mkpkg.exe" deb $arch $bin $version "$obj\hicolor" "$dist\uniwake_${version}_$arch.deb" }
    Invoke-Native "tar $arch" { tar -czf "$dist\uniwake-$version-linux-$arch.tar.gz" -C (Split-Path $bin) uniwake }
}

# Release guard: the API key saved on this PC must not be in the source or in any program built
# from it (the packages are made from these same files). Checked with the new exe itself, which
# decrypts the saved key in memory only. A hit deletes the outputs and stops the build.
$env:GOOS = $null; $env:GOARCH = $null
& $exe key scan $PSScriptRoot (Split-Path $PSScriptRoot -Parent | Join-Path -ChildPath 'README.md') $exe $obj
if ($LASTEXITCODE -ne 0) {
    Remove-Item $exe, "$dist\*$version*" -Force -ErrorAction SilentlyContinue
    throw 'The API key was found in the source or a build: outputs deleted. Remove it and build again.'
}
# Once this is a git repository, the same check runs on every commit.
if ((Test-Path (Join-Path $root '.git')) -and (Get-Command git -ErrorAction SilentlyContinue)) { git -C $root config core.hooksPath Source/githooks }

Get-Item $exe, "$dist\*$version*" | ForEach-Object {
    '{0,-42} {1,6:N1} MB  {2}' -f $_.Name, ($_.Length / 1MB), (Get-FileHash $_.FullName -Algorithm SHA256).Hash.Substring(0, 16)
}

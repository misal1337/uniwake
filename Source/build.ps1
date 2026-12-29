# Builds Uniwake for Windows, macOS and Linux from this Windows PC, offline:
#   ..\release\unsigned\Uniwake.exe                          Windows x64 (signed separately)
#   ..\release\signed\<ver>\Uniwake-<ver>-android.apk        Android, signed with the release key
#   ..\release\unsigned\Uniwake-<ver>-macOS.zip             "Uniwake.app", universal (Apple silicon + Intel)
#   ..\release\unsigned\uniwake_<ver>_amd64.deb / _arm64.deb Debian, Ubuntu, Mint, Pop!_OS, Raspberry Pi OS ...
#   ..\release\unsigned\uniwake-<ver>-linux-<arch>.tar.gz   the bare Linux binary, for other distros
# Everything is pure Go (CGO off), so the Linux binaries are static and run on any distro.
# -AndroidOnly builds just the APK and leaves release\unsigned alone.
param([switch]$AndroidOnly)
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
$full = (@($version.Split('.')) + 0, 0, 0)[0..3] -join '.'     # 2.2 -> 2.2.0.0, 2.2.5 -> 2.2.5.0
$root = Split-Path $PSScriptRoot -Parent
$dist = Join-Path $root 'release\unsigned'
$signedDir = Join-Path $root "release\signed\$version"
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

if ($AndroidOnly) {
    $exe = "$obj\keyscan.exe"    # only for the key check at the end
    Build windows amd64 $exe
} else {
# Windows: icon, version info and an asInvoker, per-monitor-DPI manifest.
$winres = if (Test-Path "$tools\go-winres.exe") { "$tools\go-winres.exe" } else { 'go-winres' }
Invoke-Native 'resources' { & $winres simply --arch amd64 --out rsrc --icon "$obj\app.ico" --manifest gui --product-name 'Uniwake' --file-description 'Uniwake' --original-filename 'Uniwake.exe' --copyright 'Copyright (c) 2026 misal1337' --product-version $full --file-version $full }
$exe = Join-Path $dist 'Uniwake.exe'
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

}

# Android (phones, tablets, Android TV): one APK for arm64-v8a and armeabi-v7a, Android 12+.
# The core is the same Go program, built as a static Linux binary with the androidapp tag and shipped
# as lib/<abi>/libuniwake.so; MainActivity.java shows its page full screen in a WebView.
# Needs, in ~\wcu-tools: android-sdk (build-tools 36.1.0, platforms\android-36) and jdk21.
$sdk = Join-Path $tools 'android-sdk'
$bt = "$sdk\build-tools\36.1.0"
$androidJar = "$sdk\platforms\android-36\android.jar"
$jdk = Join-Path $tools 'jdk21'
if ((Test-Path $bt) -and (Test-Path $androidJar) -and (Test-Path "$jdk\bin\javac.exe")) {
    $env:JAVA_HOME = $jdk
    $env:PATH = "$jdk\bin;$env:PATH"
    $ad = Join-Path $obj 'android'
    if (Test-Path $ad) { Remove-Item -Recurse -Force $ad }
    New-Item -ItemType Directory -Force "$ad\classes" | Out-Null
    foreach ($a in @(@('arm64', 'arm64-v8a'), @('arm', 'armeabi-v7a'))) {
        $env:GOOS = 'linux'; $env:GOARCH = $a[0]; $env:GOARM = '7'
        Invoke-Native "android core $($a[1])" { go build -trimpath -tags androidapp -ldflags "-s -w -X main.appVersion=$version" -o "$ad\lib\$($a[1])\libuniwake.so" . }
        Remove-Item Env:GOOS, Env:GOARCH, Env:GOARM
    }
    # Remote Desktop, for 64-bit phones and tablets: built once with android\freerdp\build-native.sh arm64-v8a.
    $rdp = Join-Path $HOME 'uniwake-freerdp\out\arm64-v8a\libuniwake-rdp.so'
    if (-not (Test-Path $rdp)) { throw "Build the Remote Desktop library first: android\freerdp\build-native.sh arm64-v8a" }
    Copy-Item $rdp "$ad\lib\arm64-v8a\"
    Copy-Item -Recurse "$PSScriptRoot\android\res" "$ad\res"
    Copy-Item -Recurse -Force "$obj\android-res\*" "$ad\res"
    $parts = $version.Split('.')
    # 2.2.5 -> 20205, 2.3 -> 20300. Up to 2.2 it was 202, so every newer build installs over older ones.
    $code = [int]$parts[0] * 10000 + [int]$parts[1] * 100 + $(if ($parts.Count -gt 2) { [int]$parts[2] } else { 0 })
    Invoke-Native 'aapt2 compile' { & "$bt\aapt2.exe" compile --dir "$ad\res" -o "$ad\res.zip" }
    Invoke-Native 'aapt2 link' { & "$bt\aapt2.exe" link --java "$ad\gen" -o "$ad\res.apk" -I $androidJar --manifest "$PSScriptRoot\android\AndroidManifest.xml" --min-sdk-version 31 --target-sdk-version 36 --version-code $code --version-name $version "$ad\res.zip" }
    $java = @((Get-ChildItem "$PSScriptRoot\android\java" -Recurse -Filter *.java).FullName) + "$ad\gen\com\github\misal1337\uniwake\R.java"
    Invoke-Native 'javac' { & "$jdk\bin\javac.exe" -source 11 -target 11 -nowarn -encoding UTF-8 -classpath $androidJar -d "$ad\classes" @java }
    $classes = @((Get-ChildItem "$ad\classes" -Recurse -Filter *.class).FullName)
    Invoke-Native 'd8' { & "$bt\d8.bat" --release --min-api 31 --lib $androidJar --output $ad @classes }
    Invoke-Native 'apk' { & "$obj\mkpkg.exe" apk "$ad\res.apk" "$ad\classes.dex" "$ad\lib" "$ad\unsigned.apk" }
    Invoke-Native 'zipalign' { & "$bt\zipalign.exe" -p -f 4 "$ad\unsigned.apk" "$ad\aligned.apk" }
    # The release signing key stays outside the repository. Updates over an installed copy need the
    # same key, so back this folder up.
    $sign = if ($env:UNIWAKE_SIGNING) { $env:UNIWAKE_SIGNING } else { Join-Path $HOME '.uniwake-android-signing' }
    $ks = Join-Path $sign 'uniwake-release.jks'
    $pass = Join-Path $sign 'password.txt'
    if (-not (Test-Path $ks)) {
        New-Item -ItemType Directory -Force $sign | Out-Null
        $pw = -join ((48..57) + (65..90) + (97..122) | Get-Random -Count 32 | ForEach-Object { [char]$_ })
        [IO.File]::WriteAllText($pass, $pw)
        Invoke-Native 'keytool' { & "$jdk\bin\keytool.exe" -genkeypair -keystore $ks -storetype PKCS12 -alias uniwake -keyalg RSA -keysize 4096 -validity 36500 -dname 'CN=Uniwake, O=misal1337' -storepass $pw -keypass $pw }
        Write-Warning "Created the Android signing key in $sign. Back it up: updates need the same key."
    }
    New-Item -ItemType Directory -Force $signedDir | Out-Null
    $apk = "$signedDir\Uniwake-$version-android.apk"
    Invoke-Native 'apksigner' { & "$bt\apksigner.bat" sign --ks $ks --ks-key-alias uniwake --ks-pass "file:$pass" --out $apk "$ad\aligned.apk" }
    Remove-Item "$apk.idsig" -ErrorAction SilentlyContinue
    Invoke-Native 'apksigner verify' { & "$bt\apksigner.bat" verify $apk }
} else {
    Write-Warning 'Android SDK or JDK not found in ~\wcu-tools: the Android app was not built.'
}

# Release guard: the API key saved on this PC must not be in the source or in any program built
# from it (the packages are made from these same files). Checked with the new exe itself, which
# decrypts the saved key in memory only. A hit deletes the outputs and stops the build.
$env:GOOS = $null; $env:GOARCH = $null
& $exe key scan $PSScriptRoot (Split-Path $PSScriptRoot -Parent | Join-Path -ChildPath 'README.md') $exe $obj
if ($LASTEXITCODE -ne 0) {
    Remove-Item $exe, "$dist\*$version*", "$ad\*.apk", "$signedDir\*$version*.apk" -Force -ErrorAction SilentlyContinue
    throw 'The API key was found in the source or a build: outputs deleted. Remove it and build again.'
}
# Once this is a git repository, the same check runs on every commit.
if ((Test-Path (Join-Path $root '.git')) -and (Get-Command git -ErrorAction SilentlyContinue)) { git -C $root config core.hooksPath Source/githooks }

Get-Item $exe, "$dist\*$version*", "$signedDir\*.apk" -ErrorAction SilentlyContinue | ForEach-Object {
    '{0,-42} {1,6:N1} MB  {2}' -f $_.Name, ($_.Length / 1MB), (Get-FileHash $_.FullName -Algorithm SHA256).Hash.Substring(0, 16)
}

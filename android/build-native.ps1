# Rebuilds libpacketslip.so for arm64-v8a, armeabi-v7a, and x86_64.
$ErrorActionPreference = "Stop"
$env:PATH += ";C:\Program Files\Go\bin"
$sdk = if ($env:ANDROID_HOME) { $env:ANDROID_HOME } else { "$env:LOCALAPPDATA\Android\Sdk" }
$ndkDir = Get-ChildItem "$sdk\ndk" -Directory | Sort-Object Name -Descending | Select-Object -First 1
if (-not $ndkDir) { throw "Android NDK not found under $sdk\ndk" }
$ndkBin = Join-Path $ndkDir.FullName "toolchains\llvm\prebuilt\windows-x86_64\bin"

$root = Split-Path -Parent $MyInvocation.MyCommand.Path
Set-Location (Join-Path $root "native")

$targets = @(
  @{ abi = "arm64-v8a";   goarch = "arm64"; cc = "$ndkBin\aarch64-linux-android24-clang.cmd" },
  @{ abi = "armeabi-v7a"; goarch = "arm";   cc = "$ndkBin\armv7a-linux-androideabi24-clang.cmd"; goarm = "7" },
  @{ abi = "x86_64";      goarch = "amd64"; cc = "$ndkBin\x86_64-linux-android24-clang.cmd" }
)

foreach ($t in $targets) {
  $outDir = Join-Path $root "app\src\main\jniLibs\$($t.abi)"
  New-Item -ItemType Directory -Force -Path $outDir | Out-Null
  $env:CGO_ENABLED = "1"
  $env:GOOS = "android"
  $env:GOARCH = $t.goarch
  if ($t.goarm) { $env:GOARM = $t.goarm } else { Remove-Item Env:GOARM -ErrorAction SilentlyContinue }
  $env:CC = $t.cc
  Write-Host "Building $($t.abi)..."
  go build -buildmode=c-shared -trimpath -ldflags="-s -w" -o "$outDir\libpacketslip.so" .
  if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
  Remove-Item "$outDir\libpacketslip.h" -ErrorAction SilentlyContinue
}
Write-Host "Done."

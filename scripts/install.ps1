# Installs Detect & Download for the current user. No administrator rights needed.
#   irm https://raw.githubusercontent.com/brazilsingh/detect-and-download/main/scripts/install.ps1 | iex
$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'
[Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls12
$base = 'https://github.com/brazilsingh/detect-and-download/releases/latest/download'
$name = 'DetectAndDownload-windows-amd64.zip'
$dir = Join-Path $env:TEMP ('dnd-' + [guid]::NewGuid())
New-Item -ItemType Directory $dir | Out-Null
try {
  Write-Host 'Downloading...'
  Invoke-WebRequest "$base/$name" -OutFile "$dir\$name" -UseBasicParsing
  Invoke-WebRequest "$base/SHA256SUMS" -OutFile "$dir\SHA256SUMS" -UseBasicParsing
  $want = (Get-Content "$dir\SHA256SUMS" | Where-Object { $_ -match "\s$([regex]::Escape($name))$" }) -split '\s+' | Select-Object -First 1
  if (-not $want -or (Get-FileHash "$dir\$name" -Algorithm SHA256).Hash -ne $want) { throw 'The checksum does not match. Nothing was installed.' }
  Expand-Archive "$dir\$name" "$dir\app"
  $old = "$env:LOCALAPPDATA\Programs\DetectAndDownload\dnd.exe"
  if (Test-Path $old) { & $old quit; Start-Sleep 2 }
  & "$dir\app\dnd.exe" install
  if ($LASTEXITCODE) { throw 'The installation did not finish.' }
  Start-Process "$env:LOCALAPPDATA\Programs\DetectAndDownload\DetectAndDownload.exe"
} finally { Remove-Item $dir -Recurse -Force -ErrorAction SilentlyContinue }

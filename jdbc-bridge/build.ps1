param(
  [string]$OutDir = (Join-Path $PSScriptRoot "build")
)
$ErrorActionPreference = "Stop"
$classes = Join-Path $OutDir "classes"
$jar = Join-Path $OutDir "jdbc-bridge.jar"
New-Item -ItemType Directory -Force -Path $classes | Out-Null
$sources = Get-ChildItem -Path (Join-Path $PSScriptRoot "src\main\java") -Recurse -Filter *.java | ForEach-Object { $_.FullName }
& javac -encoding UTF-8 -d $classes $sources
if ($LASTEXITCODE -ne 0) { throw "javac failed" }
& jar --create --file $jar --main-class studio.jdbc.JdbcBridge -C $classes .
if ($LASTEXITCODE -ne 0) { throw "jar failed" }
Write-Host "Built $jar"

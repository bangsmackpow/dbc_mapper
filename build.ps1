# Windows desktop build.
#
# -H windowsgui selects the GUI subsystem, so double-clicking the exe does not
# open a console window. The app opens the UI in the default browser on startup.
# Use the app's -open=false flag for headless/server runs.
$ErrorActionPreference = 'Stop'

go build -trimpath -ldflags '-H windowsgui' -o dbc-mapper.exe .

if (-not (Test-Path .\dbc-mapper.exe)) {
    throw 'build failed: dbc-mapper.exe was not produced'
}

Write-Host 'Built dbc-mapper.exe (no console window; browser auto-opens).'

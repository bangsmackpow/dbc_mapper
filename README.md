# DBC Mapper

[![build](https://github.com/bangsmackpow/dbc_mapper/actions/workflows/build.yml/badge.svg)](https://github.com/bangsmackpow/dbc_mapper/actions/workflows/build.yml)

Upload a DBC file, get every message and signal name back as a clean, selectable
list you can paste into another tool — plus the normalized metadata behind it.

Single Go binary with an embedded web UI. Uploads are parsed in memory and never
written to disk.

## Run

```sh
go run .
```

Then open <http://localhost:8080>. The app also opens the UI in your default
browser at startup. It listens on `0.0.0.0:8080` by default so you can reach it
from another machine on the LAN (watch for the Windows firewall prompt the first
time).

For a Windows desktop build with no console window:

```powershell
.\build.ps1
```

Double-click the resulting `dbc-mapper.exe` and the UI opens in your browser.
Logs go to `%LOCALAPPDATA%\DBC Mapper\dbc-mapper.log`; since the desktop build has
no console, stop it from Task Manager when you are done.

```sh
# different port / interface
go run . -addr 0.0.0.0:9000

# headless/server mode: do not open a browser
.\dbc-mapper.exe -open=false

# plain console build (for running under a terminal or as a server)
go build -o dbc-mapper.exe .
```

The plain `go build` produces a console-subsystem exe; running it after
`.\build.ps1` replaces the no-console version, so rebuild with `.\build.ps1` to
restore it.

## Downloads

Every push to `main` builds the Windows executable in GitHub Actions. Open the
[latest build](https://github.com/bangsmackpow/dbc_mapper/actions/workflows/build.yml)
and download the `dbc-mapper-windows` artifact — it contains `dbc-mapper.exe`
and `dbc-mapper.exe.sha256`.

Tagging a commit `v*` also publishes a GitHub Release with the same files:

```sh
git tag v1.0.0
git push origin v1.0.0
```

Or download from the current repository with the GitHub CLI:

```sh
gh run download --name dbc-mapper-windows
```

Tagged releases are available at
<https://github.com/bangsmackpow/dbc_mapper/releases>.

## What it does

- Drag and drop one `.dbc` file (max 32 MB).
- Parses `BO_` messages and `SG_` signals, including multiplexed signals,
  extended IDs, Motorola/Intel byte order, scaling, units and receivers.
- Parses `VAL_` value tables and named `VAL_TABLE_` definitions, so enum and
  state signals show their value names. (GM/Cadillac files often name a
  `VAL_TABLE_` after the signal instead of using `VAL_`.)
- **Messages** tab: one row per message, with name, ID, DLC, transmitter and
  signal count. Select rows or use "Copy visible" to copy names one per line.
- **Signals** tab: one row per signal with its message, mux, bit layout, range,
  byte order/signedness, factor/offset, unit, enum values and receivers. A blank
  unit is shown as `—`; enum signals show `enum` and their values.
- **Suggested units**: when a signal name ends in a known unit token (for
  example `CoolantTempDegC` or `Pressure_kPa`), the Signal tab shows the unit
  from the embedded `units.dat` catalog with a `?` (e.g. `DEG_C?`). This is a
  hint only — the uploaded file is never modified.
- **Lines** tab: the raw `SG_` lines, one per line, optionally narrowed to
  signals whose range is `[0|0]`. "Fill suggested units (N)" replaces a blank
  `""` with the suggested unit in this view and its download. It is disabled
  when the current lines have no suggestions; if the `[0|0]` filter hides them,
  the line count says how many are hidden. Copy or download the lines as `.txt`.
- **Simulate Min/Max**: signals with a `[0|0]` range are highlighted. The button
  (with the affected count) rewrites those ranges to `[-10000|10000]` in the
  Signals table and the Lines view. The uploaded file and the JSON are never
  modified.
- **Copy names** tab: a plain text box with one name per line. Choose messages,
  signals, or both; optionally remove duplicates. Copy or download as `.txt`.
- Parser problems (malformed lines, duplicates, signals before any message) are
  listed in a warnings panel with line numbers and the raw line. Nothing is
  dropped silently.
- File encoding: UTF-8 (including BOM) is used when valid; otherwise the file is
  decoded as Windows-1252, which is the DBC norm.
- Windows desktop build: no console window, auto-opens the UI, logs to
  `%LOCALAPPDATA%\DBC Mapper\dbc-mapper.log`, and shows a native error dialog if
  the server cannot start. Use `-open=false` for headless runs.

## API

`POST /api/parse` with a multipart form field named `file`:

```sh
curl -F "file=@testdata/sample.dbc" http://localhost:8080/api/parse
```

The snippet below is an excerpt of the response for `testdata/sample.dbc`
(the `messages` array is truncated):

```json
{
  "fileName": "sample.dbc",
  "size": 1353,
  "version": "1.0",
  "encoding": "utf-8",
  "nodes": ["ECM", "TCM", "BCM", "ABS", "GW"],
  "messages": [
    {
      "rawId": 256,
      "id": 256,
      "extended": false,
      "name": "EngineData",
      "dlc": 8,
      "transmitter": "ECM",
      "line": 17,
      "signals": [
        {
          "name": "EngineSpeed",
          "startBit": 0,
          "length": 16,
          "byteOrder": "intel",
          "signed": false,
          "factor": 0.25,
          "offset": 0,
          "min": 0,
          "max": 16383.75,
          "hasRange": true,
          "unit": "rpm",
          "receivers": ["TCM", "GW"],
          "complete": true,
          "line": 18,
          "raw": "SG_ EngineSpeed : 0|16@1+ (0.25,0) [0|16383.75] \"rpm\" TCM,GW"
        }
      ]
    }
  ],
  "warnings": [],
  "stats": { "lines": 49, "messages": 5, "signals": 15, "warnings": 0 }
}
```

`GET /api/health` returns `{"status":"ok"}`.

Each signal may also include `values` (the parsed `VAL_` table or a matching
named `VAL_TABLE_`, as `[{"value":0,"text":"Off"}, …]`) and `suggestedUnit` /
`suggestedUnitQuantity` (a name-based hint when `unit` is empty). `unit` itself
is exactly what the DBC file contains, so it is frequently `""`.

## Notes and limits

- One file per request. No upload history, database or temp files.
- No authentication. It is a local/LAN tool; do not expose it to the internet
  as-is.
- Extended frames are detected from bit 31 **or** from an ID that cannot fit in
  11 bits, because vendor files do both.
- DLC is reported as written (including ISO-TP conventions like 100).
- Simulate Min/Max is display/export only: bounds are fixed at -10000 and 10000,
  and only signals whose range is exactly `[0|0]` are changed. Signals with no
  range section are left alone.
- An empty unit (`""`) is normal in DBC files and is often correct: many
  state/bitfield signals are enumerations, not measurements. The parser reports
  `VAL_`/`VAL_TABLE_` values for those instead of inventing a unit.
- `VAL_` lookup is exact first, then case-insensitive, because some files write
  `KickDownPressed` in `SG_` and `KickdownPressed` in `VAL_`.
- A `VAL_TABLE_` is attached to a signal when the table name matches the signal
  name (case-insensitive) and the signal has no `VAL_`. This is how GM/Cadillac
  files define many enums.
- Suggested units are heuristic and display/export only. They come from a unit
  symbol at the end of the signal name (`...DegC`, `..._kPa`, `...Rpm`) matched
  against the embedded `units.dat` catalog. Ambiguous symbols (e.g. `ms`,
  `in`, `min`) and single-letter units (`_V`, `_C`) are skipped, and a signal
  that already has a unit or an enum table never gets a suggestion. One-to-four
  bit signals are treated as status flags and are never suggested for.
- The embedded unit catalog is `internal/dbc/units.dat`, a copy of
  `testdata/units.dat`; a test fails if the two drift apart.
- The parser is deliberately forgiving. Check the warnings panel when a file
  looks wrong.

## Validation

Tested against a 215-file public corpus (13,288 messages, 344,233 signals):
the OBD2 DBC v4.5 database, the 2.3 MB J1939 database, cantools and canmatrix
test suites, comma.ai `opendbc`, rusEFI, Nissan Leaf, Kona EV, Tesla CAN,
ISOBUS/J1939 ag, and several other vehicle databases. Every `BO_` and `SG_`
line outside comment blocks was accounted for. The corpus produced six
warnings, all genuine defects in the source files (three duplicate message IDs
in format-conversion fixtures, three `VAL_` lines pointing at signals that do
not exist). Also exercised with malformed input (warnings shown with line
numbers), a 4 MB file, and a 34 MB file (rejected with HTTP 413).

### Corpus sources

The validation corpus was assembled from these public repositories:

- [commaai/opendbc](https://github.com/commaai/opendbc)
- [cantools/cantools](https://github.com/cantools/cantools)
- [ebroecker/canmatrix](https://github.com/ebroecker/canmatrix)
- [chris-youngblut-solutions/opendbc-ag](https://github.com/chris-youngblut-solutions/opendbc-ag)
- [nberlette/canbus](https://github.com/nberlette/canbus)
- [projectgus/kona-ev-dbc](https://github.com/projectgus/kona-ev-dbc)
- [dalathegreat/leaf_can_bus_messages](https://github.com/dalathegreat/leaf_can_bus_messages)
- [talas9/tesla-can-signal-db](https://github.com/talas9/tesla-can-signal-db)
- [rusefi/rusefi](https://github.com/rusefi/rusefi)

The external DBC files are not committed; point `DBC_FIXTURES` at a local
directory as described below.

## Development

```sh
go test ./...
go vet ./...
```

To run the parser against a directory of real DBC files:

```sh
DBC_FIXTURES=/path/to/dbc/files go test ./internal/dbc -run TestParseRealFixtures -count=1 -v
```

On Windows PowerShell:

```powershell
$env:DBC_FIXTURES = "C:\path\to\dbc\files"; go test ./internal/dbc -run TestParseRealFixtures -count=1 -v
```

The fixture test also verifies that every `BO_` and `SG_` line outside comment
blocks produced a parsed message or signal, so a dropped line fails the run.
Use `-count=1` because the external files are outside Go's test cache.

`testdata/sample.dbc` is a small hand-written file with standard and extended
messages, multiplexing and signed signals.

## Docker (later)

The binary is self-contained, so a two-stage `Dockerfile` only needs the Go
builder image and a scratch/distroless runtime, exposing 8080 and running with
`-addr 0.0.0.0:8080`.

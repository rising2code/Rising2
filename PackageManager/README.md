# PackageManager

Installs the Rising2 game files as small versioned packages, so one part (e.g. the EXEs) can be updated or
reset without downloading the big textures again. A Go library plus a CLI, `r2pkg`.

The formats and rules are in [PKG_STRUCT.md](PKG_STRUCT.md). Run `r2pkg` without arguments to list the commands.

## Build and test

```
docker build --output dist .
docker compose -f docker-compose.test.yml up --build --abort-on-container-exit --exit-code-from test
```

The first runs the tests and writes `dist/r2pkg.exe` and `dist/r2pkg` (Linux). The second tests the S3 upload
against a local S3 server.

## Try it with a local folder instead of S3

PowerShell, in the folder of `r2pkg.exe`:

```powershell
$env:R2PKG_STORE = $env:R2PKG_LOCAL_STORE = "E:\mock"
.\r2pkg pack E:\some\folder EXES 1.0.0     # same structure as the game folder
# optional: add dependsOn / ignore / ... to the manifest.yaml it names
.\r2pkg publish EXES 1.0.0
.\r2pkg download EXES                      # into Rising2-data next to r2pkg.exe
.\r2pkg verifyAll
```

# Rising2 PackageManager: package structure

How packages are stored, installed and published. v1 implements all of it except section 11.
Changed after test 1: `ignore` no longer affects updates (`onlyIfNotExist` does), more is stashed, and every command
lists what it did.

## 0. Goal

Replace "one big zip" with small versioned packages, so one part (e.g. only the EXEs) can be installed,
updated or reset without touching the big textures. Starting from an empty `$root`, you only **add**
packages until all needed files are there. The final state (e.g. which map pack is active) is "brewed"
from those files later, by the launcher or server, not by this tool.

One Go library, used by a thin CLI, the Launcher, and later the server download container.

## 1. Decisions

| Topic | Decision |
|---|---|
| Overlapping packages | Layers: the highest package owns the file, an update keeps its place (section 4) |
| Dirty files | The CRC says *whether* a file is dirty, the name says *who* can restore it |
| Bucket | Public read. The URL is only in the launcher exe, which is behind the captcha. It can be found by inspecting the exe, so nothing secret may be in the bucket |
| `Packages.yaml` signature | Not in v1; HTTPS only |
| Downloaded zips | Deleted after extracting |
| EXEs | `Rising2.exe` and `Rising2_server.exe`, fully patched, plus the untouched `.exe.orig` files |
| Existing installs | Not adopted in v1 |
| "Do reverse" | The base ships your textures; the originals are a separate CUSTOM package |
| Optional packages | No such flag. Every package may or may not be installed; only `dependsOn` is mandatory |
| Stash | Never automatic: the user sees the list and chooses (section 5) |
| Packing | `pack` only lists files and hashes. The author writes `dependsOn`, `hint`, `ignore` and `remove` by hand (section 6) |
| `$root` | `Rising2-data/` next to the exe, so it can't be confused with this git repo |
| Large downloads | Over 100 MB: print a warning and continue |
| `clear()` | Deletes everything in `$root`, after asking about files that would be lost |

## 2. Remote layout

The same tree is used on S3 and in a local folder (the mock).

```
Packages.yaml                     the only file that changes in place
pkgs/
  EXES/
    1.0.0/
      manifest.yaml
      files.zip
    1.1.0/
      manifest.yaml
      files.zip
  LOGS/
    1.0.0/
      manifest.yaml
      files.zip
```

* The structure is fixed, so no yaml contains these paths:
  `pkgs/{name}/{version}/manifest.yaml` and `pkgs/{name}/{version}/files.zip`.
* Names and versions become folders, so names allow only letters, digits, `-` and `_`, and versions are
  always three numbers.
* A published version is **immutable**; a fix is a new version.
* **SHA3 always means SHA3-384** (96 hex characters).

### YAML style

Every YAML file is meant to be read by people, including the generated ones:

* Keys are full words in camelCase: `dependsOn`, `minVersion`, `sizeBytes`.
* Short values share one `props` line. The path comes last, on its own line and in quotes, so a long
  path never hides the other values.
* Hashes also get their own line. Only a long path or hash may pass 80 characters.
* An empty line between sections, but not between the entries of a list such as `files`.
* A comment where a value isn't obvious.
* `files` is sorted by path, so two versions are easy to compare.

### Packages.yaml

```yaml
schemaVersion: 1

packages:
  - name: EXES
    description: "Patched game and server, plus the original EXEs"
    guiText: "Original Base Game"
    versions:
      - version: 1.1.0
        sha3: "<sha3 of its manifest.yaml>"
      - version: 1.0.0
        sha3: "<sha3 of its manifest.yaml>"

  - name: CUSTOM-original-textures
    description: "Original 2008 textures"
    guiText: "Extra fun packs"
    versions:
      - version: 1.0.0
        sha3: "<sha3 of its manifest.yaml>"
```

* `latest` is the highest version number.
* `description` and `guiText` are copied from the latest version's manifest, so a GUI can show the list
  without downloading any manifest. `guiText` is optional: a package without it has no such line, and a GUI
  must show it without a group.

### Package manifest

```yaml
schemaVersion: 1
name: EXES
version: 1.1.0
description: "Patched game and server, plus the original EXEs"
guiText: "Original Base Game"  # optional: group in the launcher, only for display

# minVersion and maxVersion are optional, and both are inclusive.
dependsOn:
  - name: COMMON
    minVersion: 1.0.0
    maxVersion: 1.9.9

zip:
  sizeBytes: 9123456
  sha3: "<sha3 of files.zip>"

# Exact paths, relative to $root.
files:
  - props: { crc32: "5e6f7a8b", sizeBytes: 6922240 }
    path: "bin/win32/DedicatedServer.exe.orig"
  - props: { crc32: "1a2b3c4d", sizeBytes: 6455296 }
    path: "bin/win32/Rising2.exe"
  - props: { crc32: "9c0d1e2f", sizeBytes: 6922240 }
    path: "bin/win32/Rising2_server.exe"
  - props: { crc32: "3a4b5c6d", sizeBytes: 6455296 }
    path: "bin/win32/RisingEagle.exe.orig"

# Explains where an unknown file probably came from. Changes nothing.
hint:
  - text: "Backup of a patched exe"
    path: "bin/win32/*.exe.bak"

# Skipped by verify, resetAll, pop and delete. Updates don't look at it.
ignore:
  - text: "Copies made by the launcher"
    path: "bin/win32/Rising2.exe_DUP??.exe"

# Deleted by resetAll. Only for files that break the game.
remove: []
```

* **SHA3** proves a download is right. **CRC32** quickly finds changed local files. It is the same CRC32
  that zip files already store, so extraction checks it too. It detects changes, not tampering.
* The zip holds exactly the paths in `files`; otherwise the install is refused.
* `files` never has wildcards. The rules may: `?` = one character, `*` = anything inside one folder,
  `**` = any folder depth.
* **`onlyIfNotExist: true`** in a file's `props`: installing or updating never replaces a file that is
  already there, edited or not. Without it, an update replaces the file like any other, and asks first if
  the player changed it.
* **Settings and logs need both:** `onlyIfNotExist` so updates leave them alone, and an `ignore` rule so
  `verify` and `resetAll` do. With only `onlyIfNotExist`, a kept old file shows as `modified`.

```yaml
files:
  - props: { crc32: "1a2b3c4d", sizeBytes: 812, onlyIfNotExist: true }
    path: "bin/settings.n2"
```

## 3. Local layout

Everything sits next to the running exe (not the current folder, which differs when started from a
shortcut or a terminal). `$root` holds only game files.

```
r2pkg.exe  (or the Launcher)
Rising2-data/                     $root: only files extracted from packages
  bin/  data/  ...
.r2pkg/                           tool data
  installed.yaml                  packages, versions and layer order
  manifests/                      manifests of installed versions (verify works offline)
  tmp/                            downloads and staging, emptied on start
stash/
  2026-12-22_153000/              stashed files, same paths as under $root
```

* There is no `$root` option in the CLI. The library accepts another **base folder** (the one holding all
  three), which the tests need.
* In the server container the exe must sit on the mounted volume, so all three folders survive a restart.

## 4. Layers

`installed.yaml` lists packages from bottom to top:

```yaml
schemaVersion: 1

# First = bottom layer, last = top layer.
layers:
  - name: COMMON
    version: 1.0.0
  - name: EXES
    version: 1.1.0
```

1. A newly installed package goes on top. Missing dependencies go directly below it.
2. An update keeps the package's place.
3. If several packages have the same path, the **highest** one owns it.
4. For an owned file, only the `ignore` rules of its owner and the packages above it count. So a mod that
   ships `settings.n2` without ignoring it does replace the player's copy (after asking).
5. When a file's owner changes (install, update, pop, delete), the new owner's copy is written.

So the expected content of every file is always known. `clear()` and re-download stays the simplest way
out if something is still wrong.

### File states

| State | Meaning | Clean? |
|---|---|---|
| `ok` | matches its owner's CRC | yes |
| `shadowed` | a higher package owns this path | yes |
| `ignored` | matches an `ignore` rule, even if changed or missing | yes |
| `modified` | owned, but the CRC or size differs | no |
| `missing` | owned, but not on disk | no |
| `removable` | not owned, matches a `remove` rule | no |
| `addition` | not owned, no rule; shown with its `hint` if there is one | no |

An emptied file is `modified` like any other change.

If rules disagree: an owned file is never `removable`; otherwise the highest package's rule wins, and
within one package `ignore` beats `remove`.

## 5. Functions (library = CLI)

Functions marked **S** can destroy files that no package has, so they take `onDirty` (see Stash).

| Function | S | What it does |
|---|---|---|
| `downloadManifest()` | | Fetch `Packages.yaml`: all available packages |
| `downloadPkgManifest(pkg, ver=latest)` | | Fetch one package manifest and check its SHA3 |
| `download(pkg, ver=latest)` | S | Download, check, extract. Fails if a dependency is missing |
| `downloadTree(pkg, ver=latest)` | S | The same, with missing dependencies first. An installed dependency that doesn't fit moves to a version that does |
| `update(pkg)` | S | Move to the latest version in the same layer, with any new dependencies. Files the new version dropped are removed |
| `verify(pkg, ignored?)` | | Check its files against the local manifest. No network |
| `verifyTree(pkg, ignored?)` | | `verify` for the package and its dependencies |
| `verifyAll(ignored?)` | | Every package, plus additions and files claimed by several packages. The real "clean" check |
| `reset(file, pkg?, ver=local\|latest)` | S | Restore one file; `pkg` defaults to the owner, `local` is the installed version |
| `resetAll(ignored?)` | S | Restore `modified` and `missing`, remove additions and `removable` |
| `top(ignored?)` | | Show the top layer and what `pop` would do. Changes nothing |
| `pop(ignored?)` | S | Remove the top layer and restore what it shadowed. Shows the same as `top` and always confirms |
| `delete(pkg, ignored?)` | S | The same for any layer, without the extra confirmation. Refused if another package depends on it |
| `clear()` | S | Delete everything in `$root` and set `layers: []`. Doesn't touch the stash |
| `clearStash()` | | Delete all stashes. The CLI shows how many files and confirms |
| `pack(...)`, `publish(...)` | | Publisher side, section 6 |

### Stash

1. The function first works out which files would lose content that no package has: everything it is about
   to replace or delete that is `modified`, an addition, `ignored` or `removable`.
2. If there are any, `onDirty` decides:

| `onDirty` | Result |
|---|---|
| `ask` (default) | **Change nothing** and return a "dirty files" error that carries the list |
| `stash-unknown` | Move `modified` files and additions to `stash/{date}/`, then continue. The others are lost |
| `stash-all` | Move all of them there, also `ignored` and `removable` |
| `discard` | Continue; they are deleted or overwritten |

The CLI shows the numbers: `[s]tash-unknown (3), stash-[a]ll (6), [d]elete (6), or [c]ancel?`, and repeats
the answer. `stash-unknown` isn't offered when it would keep nothing.

The CLI and Launcher call with `ask`, show the list, let the user pick stash, delete or cancel, and call
again. If nothing would be lost, no question is asked, except for `clear()` and `pop()`, which always confirm
(`--yes` skips that, but never the question about lost files).

The list comes inside the error instead of from a separate `getStashFiles()`, because it depends on the
operation: `update(EXES)` and `clear()` affect different files.

Stashes are never deleted automatically, only by `clearStash()`. A server has nobody to ask, so its
container passes `stash-all` or `discard` itself.

### Ignored files

`verify*`, `resetAll`, `top`, `pop` and `delete` leave ignored files alone, also missing ones, and say how many
they skipped. Two options include them. Both work in all of these commands, and every message names both:

| Option | Which | Example |
|---|---|---|
| `--with-downloaded-ignored` | those an installed package has | settings, logs |
| `--ignored` | also those the game or player made | screenshots |

`resetAll` then restores the ones a package has and removes the others. A stash question comes first, as always.

### What a command says

Every command that changes files lists each one with its new state and the reason, then the totals:

```
COMMON: 1.0.0 -> 1.1.0
  deleted  bin/startup.tcl  [COMMON 1.0.0 -> (none)]
  added    data/textures/roof.dds  [(none) -> COMMON 1.1.0]
  kept     bin/settings.n2  [SETTINGS 1.0.0 -> onlyIfNotExist in SETTINGS 1.1.0]
  1 added, 1 deleted, 1 kept
```

The reason also names the package whose rule covers the file:

| Reason | Meaning |
|---|---|
| `no exact pkg` | in no package's file list: made by the player or the game |
| `no exact pkg, removable in COMMON 1.0.0` | the same, but a `remove` rule of COMMON covers it |
| `no exact pkg, ignored in LOGS 1.0.0` | the same with an `ignore` rule |
| `SETTINGS 1.2.0, changed by hand, ignored in SETTINGS 1.2.0` | in a package's file list, and ignored |

Two words for a path that several packages have, whatever its content:

* **overlap**: the highest package's file is in place. That is part of `ok`, so it is only counted:
  `8 ok (1 overlap), 2 ignored`.
* **shadowed**: seen from one package, a higher one's file is used instead. `verify(pkg)` lists these as a
  warning, but the result is still clean. `verifyAll()` checks every package, so it has none.

If nothing changed it says `0 files updated`. Above 50 files per kind the rest is only counted, unless
`--verbose`. `reset` first shows the file's size, CRC32 and SHA3, or "not found" and the most similar name.
Unknown packages, commands and options also get a "did you mean".

### pop

* Refused if another package needs the top one. That is rare: dependencies are normally below.
* A shadowed file can belong to **any** lower layer, not only the new top one. Only the packages that own
  such files are downloaded again, in their installed versions.
* Downloads happen before anything is removed, so a failed `pop()` changes nothing.

### Other rules

* **Large downloads:** the sizes are known from the manifests, so if one command is about to download more
  than 100 MB in total, it prints a warning with the size first and then continues.
* **Install:** download to `tmp` → SHA3 → extract to `tmp` with CRC → move into place → update
  `installed.yaml`. A failed download or check changes nothing. If the final moves are interrupted,
  `verifyAll` shows it and running the install again repairs it.
* **Versions:** take the highest version that fits every `minVersion` and `maxVersion`. If none fits, or
  there is a cycle, stop and name the packages involved. An update that breaks an installed package's
  `maxVersion` is refused, with a message that names both; nothing changes.
* **`reset` with `ver=latest`** is refused when latest isn't the installed version, and points to
  `update`. Otherwise one file would be newer than its package and always show as `modified`.

## 6. Publishing

Only `pack` zips. `publish` only touches `Packages.yaml` (and uploads).

1. **`pack(folder, pkg, ver)`** zips the folder and writes `files.zip` and `manifest.yaml` into the local
   store: only the file list, sizes and hashes. The folder has the same structure as `$root`.
2. **The author edits `manifest.yaml`** if the package needs a description, dependencies or rules.
3. **`publish(pkg, ver, s3=false)`** hashes the finished `manifest.yaml` and adds the version to the local
   `Packages.yaml`. With `s3=true` it also uploads it to S3.

`pack` doesn't touch `Packages.yaml`: that holds the manifest's SHA3, which changes with every edit. So
after editing a manifest again, run `publish` again.

A fresh manifest shows where the manual parts go, as comments:

```yaml
schemaVersion: 1
name: EXES
version: 1.1.0
description: ""

# Optional, written by hand. Remove the "#" to use:
#
# guiText: "Extra fun packs"   # group in the launcher
#
# dependsOn:
#   - name: COMMON
#     minVersion: 1.0.0
#     maxVersion: 1.9.9
#
# hint:                    # explains an unknown file, changes nothing
#   - text: "Backup of a patched exe"
#     path: "bin/win32/*.exe.bak"
#
# ignore:                  # verify and resetAll skip these; updates don't
#   - text: "Game settings"
#     path: "bin/settings.n2"
#
# remove:                  # resetAll deletes these, only if it breaks the game
#   - text: "Why it must go"
#     path: "bin/bad_file.tcl"
#
# For a file that updates must not replace (settings, logs), add to its props below:
#   onlyIfNotExist: true

zip:
  sizeBytes: 9123456
  sha3: "<sha3 of files.zip>"

files:
  - props: { crc32: "1a2b3c4d", sizeBytes: 6455296 }
    path: "bin/win32/Rising2.exe"
```

* Rules and `onlyIfNotExist` are **not** copied from the previous version. Forgetting `onlyIfNotExist` in a
  new `SETTINGS` version would replace players' settings (after asking), so copy them over by hand.
* `pack` refuses to overwrite an existing manifest, so hand-written rules aren't lost. To pack again,
  delete that version's folder.
* A version that is already on S3 can't be replaced.
* The upload order is zip, manifest, `Packages.yaml`, so players never see half a version.
* `publish` adds to the `Packages.yaml` that is on S3; it never replaces it with the local one, which may
  hold test packages.

## 7. Store: S3 or local folder

The rest of the library only sees a small store with `get`, `put` and `exists`. Configuration picks which
one is behind it:

| Store | Used for | How |
|---|---|---|
| Folder | mock, tests, `pack` | plain files |
| HTTPS | players and servers | plain GET from the public bucket, no keys |
| S3 | `publish` | signed upload with keys |

| Variable | Example | Default |
|---|---|---|
| `R2PKG_STORE` | `E:\mock` or `https://<bucket>.<endpoint>/<prefix>` | the public URL built into the exe (`STORE_URL` when building; not chosen yet) |
| `R2PKG_LOCAL_STORE` | `E:\mock` | none; needed by `pack` and `publish` |
| `R2PKG_S3_ENDPOINT`, `_REGION`, `_BUCKET`, `_PREFIX` | | none; needed by `publish` |
| `R2PKG_S3_ACCESS_KEY`, `_SECRET_KEY` | | none; needed by `publish` |
| `R2PKG_S3_ACL` | `public-read` | none: the bucket's own policy decides who can read |

* Switching from mock to real is only `R2PKG_STORE`; no code changes.
* The signed S3 code is a separate Go package that the Launcher doesn't import. Keys come only from the
  environment and are never built into an exe.
* `Game.zip` is already served by plain HTTPS from a public OVH bucket (`GAME_ZIP_URL`), so this kind of
  download already works there.
* S3 upload is tested in Docker against a local S3-compatible server, then once against the real bucket.

## 8. Safety rules

* Reject absolute paths, `..`, drive letters, `:` and links, in zips and in rules.
* Compare paths ignoring case (Windows), but write the manifest's exact spelling (Linux servers). Two
  paths that differ only by case are refused.
* **Every file stays byte-identical**, text included: no line ending or encoding changes, ever.
* Refuse a `remove` rule that starts with a wildcard folder, such as `**` or `*/...`.
* If the game is running, its EXEs are locked: check before changing anything and say so.

## 9. Proposed packages

Sizes are from the local `Install_4` (2.9 GB, not a clean install), before compression.

| Package | Content | Size |
|---|---|---|
| `COMMON` | `bin` scripts and DLLs, `common/`, small `data` folders | small |
| `COMMON-TEXTURES` | `data/textures`, `data/atlastextures`; to be split further | 970 MB |
| `COMMON-SFX` | `data/sfx` | 392 MB |
| `COMMON-MODELS` | `data/meshes`, `animations`, `speedtree` | 525 MB |
| `MAPS-STOCK` | `data/levels/**` + `bin/stock_gameserver.tcl` | 786 MB |
| `EXES` | `Rising2.exe`, `Rising2_server.exe` and the `.exe.orig` files | about 26 MB |
| `SETTINGS` | default settings, all ignored after install | tiny |
| `LOGS` | empty log files, all ignored after install | none |
| `MAPS-{pack}`, `CUSTOM-{name}`, `UTIL-{name}` | extra content | |

Notes:

* **Splitting a package later:** when files move from `COMMON-TEXTURES` to a new package, the new version
  of `COMMON-TEXTURES` must list the new package in `dependsOn`. Otherwise an update only removes them.
* **`gameserver.tcl`:** packages ship `{pack}_gameserver.tcl`. The brewed `gameserver.tcl` is in the maps
  package's `ignore`, and whoever brews it checks it.
* **A stray `*.n2` in a level folder can block joining**, because the game compares the number and CRC of
  the `*.n2` files there. `Install_4` has had an `x_range - Copy.n2`. `verifyAll` shows additions under
  `data/levels/` first.
* **Never change a published map in place.** Give it a new folder name; otherwise two map packs can need
  different content at the same path.
* **`_DUP` EXEs** are made by the Launcher from `Rising2.exe`. They are ignored here, so the Launcher
  must recreate them after an EXE update.
* **EXEs patched later by the Launcher** from `.exe.orig` need their own names. Patching `Rising2.exe`
  itself would show as `modified`.

### The new EXE names touch other modules

| Where | Today |
|---|---|
| `ServerGuiAutomation` (`r2launch.c`, `docker/entrypoint.sh`) | default `Official_DedicatedServer_131.exe`; can be set with `R2_EXE` / `R2_SERVER_EXE` |
| `Launcher` duplicate client (`win32_windows.go`, UI texts) | the file dialog filters `RisingEagle*.exe` |
| `MapEditor/src/renderer/app/props.js` | looks for `RisingEagle.exe.original`, `RisingEagle.exe`, `Official_DedicatedServer_131.exe` |

`Rising2_server.exe` must be based on the **official** server: the unofficial one has the rank reports
removed. The log names below are from the current EXEs; check them once with the renamed ones.

### SETTINGS

```yaml
# Written by hand in manifest.yaml
description: "Default settings"

# Shipped once, then they belong to the player. Every file also has onlyIfNotExist: true.
ignore:
  - text: "Dedicated server profiles"
    path: "bin/DedicatedServer.ini"
  - text: "Order of Battle, written by its dialog"
    path: "bin/oob.n2"
  - text: "Server bans"
    path: "bin/serverblacklist.txt"
  - text: "Game settings"
    path: "bin/settings.n2"
  - text: "Key bindings"
    path: "bin/userinput.n2"
```

### LOGS

The zip has empty `RisingEagle.log`, `RisingEagleDS.log` and `StandAloneMessagesLog.txt`, plus an empty
`data/screenshots/.keep`, because zips are only files here and the folder must exist. The logs have
`onlyIfNotExist: true`.

```yaml
# Written by hand in manifest.yaml
description: "Empty log files and the screenshots folder"

ignore:
  - text: "Client logs (.log, .l00, .l01...)"
    path: "RisingEagle.l*"
  - text: "Dedicated server log"
    path: "RisingEagleDS.l*"
  - text: "Dedicated server status text"
    path: "StandAloneMessagesLog.txt"
  - text: "Monthly dedicated server log"
    path: "bin/Dedicated_Server_Log_*.txt"
  - text: "Created by the game"
    path: "storage.d*"
  - text: "Player's screenshots"
    path: "data/screenshots/screenshot*"
```

## 10. Code layout

```
PackageManager/
  formats.go             the YAML files: reading, checking, writing
  paths.go               path safety and wildcards
  store.go               local folder and HTTPS stores
  publish.go             pack, publish
  manager.go             layers, owners, dependencies
  verify.go              file states
  change.go              install, update, reset, pop, clear, stash
  info.go                file details and "did you mean"
  s3store/               signed S3 upload, only used by the CLI
  cmd/r2pkg/             CLI
  Dockerfile             tests, then builds the Windows and Linux exe
  docker-compose.test.yml   tests the S3 upload against a local S3 server
```

* All builds and tests run in Docker, with generated text and binary files in temporary folders.
* SHA3 and CRC32 come from Go's standard library; YAML needs one dependency.
* The Launcher will later import the library from the sibling folder, so its Docker build must then see
  `PackageManager/` too (today it only sees `Launcher/`).

## 11. Not in v1

`Packages.yaml` signature, lock file (two PackageManagers at once), binary deltas, adopting existing
installs, brewing `gameserver.tcl`, patching `.exe.orig`, Launcher UI.

**Open: several installs that share their lower layers.** For example two installs that differ only in the
top layer. Today each base folder is a full install of its own, so shared textures are on disk twice.

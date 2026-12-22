"""Version 1, test batch 3: one long timeline, after the notes on batch 2. No real game files.

    docker build --output dist .          (in PackageManager/)
    python report/v1_test3_batch.py       writes report/v1_test3_batch.html
"""
import os, shutil, sys
from snapshots import DATA, HERE, REMOTE, TARGET, Run, fake

r = Run()
cli = lambda *a, **k: lambda: r.cli(*a, **k)
hand = lambda text, fn: lambda: r.hand(text, fn)


def packed(pkg, ver):
    return f"+ pkgs/{pkg}/{ver}/manifest.yaml; + pkgs/{pkg}/{ver}/files.zip; "


BOTH = "--ignored/--with-downloaded-ignored"
BASE_GAME, FUN, UTIL = "Original Base Game", "Extra fun packs", "Utility Scripts"


def release(pkg, ver, rules="", gui=BASE_GAME, once=()):
    """pack, edit the manifest, publish"""
    what = [f'guiText: "{gui}"'] * bool(gui) + [f"onlyIfNotExist: true   for {o}" for o in once] + [rules]
    return [cli("pack", str(HERE / "source" / pkg / ver), pkg, ver),
            hand(f"Edit the manifest of {pkg} {ver}, add:\n" + "\n".join(what).strip(), lambda: r.rules(pkg, ver, rules, gui, once)),
            cli("publish", pkg, ver)]


WALL, FLOOR, ROOF, NEON = (f"data/textures/{n}.dds" for n in ("wall", "floor", "roof", "neon"))
STARTUP, LEVEL = "bin/startup.tcl", "data/levels/eiffel/eiffel.n2"
CLIENT, SERVER = "bin/win32/Rising2.exe", "bin/win32/Rising2_server.exe"
CFG, MOTD, RULES = "bin/settings.n2", "bin/motd.txt", "bin/server_rules.txt"
LOG, KEEP = "RisingEagle.log", "data/screenshots/.keep"

COMMON_RULES = '''hint:
  - text: "Backup made by an editor"
    path: "bin/*.bak"
remove:
  - text: "Crashes the game"
    path: "bin/broken.tcl"
'''
SETTINGS_RULES = '''ignore:
  - text: "Game settings"
    path: "bin/settings.n2"
'''
LOGS_RULES = '''ignore:
  - text: "Game log"
    path: "RisingEagle.l*"
  - text: "Player's screenshots"
    path: "data/screenshots/screenshot*"
'''
MOTD_IGNORE = '''ignore:
  - text: "Message of the day, now the player's"
    path: "bin/motd.txt"
'''


def exes_rules(low):
    return f"dependsOn:\n  - name: COMMON\n    minVersion: {low}\n    maxVersion: 1.9.9\n"


# ------------------------------------------------------------------------------------------
r.chapter = "1. Publishing"

common1 = {STARTUP: b"startup v1\r\n", WALL: fake("wall1"), FLOOR: fake("floor"), LEVEL: fake("level", 800)}
exes1 = {CLIENT: b"MZ\0" + fake("client1", 3000), SERVER: b"MZ\0" + fake("server", 3000)}


def create():
    r.source("COMMON", "1.0.0", common1)
    r.source("EXES", "1.0.0", exes1)
    r.source("SETTINGS", "1.0.0", {CFG: b"volume=1\r\n"})
    r.source("LOGS", "1.0.0", {LOG: b"", KEEP: b""})
    r.source("CUSTOM-walls", "1.0.0", {WALL: fake("customwall", 2500), NEON: fake("neon", 500)})


r.step("Create the source folders", "Five packages to be, each with the same structure as the game folder.",
       hand("Create the files", create))
r.step("pack COMMON", "Writes files.zip and manifest.yaml. No Packages.yaml yet, so players can't see it.",
       cli("pack", str(HERE / "source/COMMON/1.0.0"), "COMMON", "1.0.0", says="Packed files.zip and manifest.yaml"), remote=packed("COMMON", "1.0.0"))
r.new("Your note 2: a packed manifest no longer has an empty guiText, only a commented example.")
r.step("pack the same version again", "Refused, so rules written by hand aren't lost.",
       cli("pack", str(HERE / "source/COMMON/1.0.0"), "COMMON", "1.0.0", code=1, says="already exists"))
r.step("Publish EXES before the package it needs", "pack works, publish is refused: COMMON isn't published yet. No Packages.yaml.",
       *release("EXES", "1.0.0", exes_rules("1.0.0"), gui="")[:2], cli("publish", "EXES", "1.0.0", code=1, says="isn't published there yet"),
       remote=packed("EXES", "1.0.0"))
r.step("Add rules and a guiText to COMMON by hand", "Only its manifest changes.",
       hand(f'Edit the manifest of COMMON 1.0.0, add:\nguiText: "{BASE_GAME}"\n{COMMON_RULES}', lambda: r.rules("COMMON", "1.0.0", COMMON_RULES, BASE_GAME)),
       remote="~ pkgs/COMMON/1.0.0/manifest.yaml")
r.step("publish COMMON, then EXES", "Only Packages.yaml changes. publish doesn't zip: the zips and manifests stay as they are.",
       cli("publish", "COMMON", "1.0.0", says="weren't changed"), cli("publish", "EXES", "1.0.0"), remote="+ Packages.yaml")


def typo():
    r.rules("SETTINGS", "1.0.0", SETTINGS_RULES.replace("ignore:", "ignores:"), BASE_GAME, [CFG])


def fix_typo():
    p = REMOTE / "pkgs/SETTINGS/1.0.0/manifest.yaml"
    p.write_bytes(p.read_bytes().replace(b"\nignores:", b"\nignore:"))


r.step("publish SETTINGS with a typo in a rule", "Refused, because of the unknown word 'ignores'. Packages.yaml doesn't change.",
       cli("pack", str(HERE / "source/SETTINGS/1.0.0"), "SETTINGS", "1.0.0"),
       hand("Edit the manifest: onlyIfNotExist: true for the settings, but write 'ignores:' instead of 'ignore:'", typo),
       cli("publish", "SETTINGS", "1.0.0", code=1, says="ignores"), remote=packed("SETTINGS", "1.0.0"))
r.step("Fix the typo and publish", "SETTINGS is added to Packages.yaml.", hand("Change 'ignores:' to 'ignore:'", fix_typo),
       cli("publish", "SETTINGS", "1.0.0"), remote="~ pkgs/SETTINGS/1.0.0/manifest.yaml; ~ Packages.yaml")
r.step("Release LOGS and CUSTOM-walls", "Two more packages. LOGS holds only empty files.",
       *release("LOGS", "1.0.0", LOGS_RULES, once=[LOG]), *release("CUSTOM-walls", "1.0.0", gui=FUN),
       remote=packed("LOGS", "1.0.0") + packed("CUSTOM-walls", "1.0.0") + "~ Packages.yaml")

# ------------------------------------------------------------------------------------------
r.chapter = "2. Installing and updating"

r.step("downloadManifest", "Lists five packages with their group. EXES has no guiText, so it has no group. Nothing changes on disk.",
       cli("downloadManifest", says=["COMMON", f"[{BASE_GAME}]", f"[{FUN}]", "LOGS", "\nEXES                     \n"]))
r.new("Your note 2: guiText is optional. EXES has none, neither in its manifest nor in Packages.yaml.")
r.step("download EXES without what it needs", "Refused: COMMON isn't installed.", cli("download", "EXES", code=1, says="downloadTree gets it too"))
r.step("downloadTree EXES", "COMMON and EXES are installed, COMMON below.",
       cli("downloadTree", "EXES", says=["COMMON: (none) -> 1.0.0", f"added    {CLIENT}  [(none) -> EXES 1.0.0]", "6 added"]),
       data="; ".join("+ " + p for p in [*common1, *exes1]), layers="COMMON 1.0.0 < EXES 1.0.0")
r.step("download SETTINGS and LOGS", "The settings file, an empty log and the screenshots folder.",
       cli("download", "SETTINGS"), cli("download", "LOGS"), data=f"+ {CFG}; + {LOG}; + {KEEP}",
       layers="COMMON 1.0.0 < EXES 1.0.0 < SETTINGS 1.0.0 < LOGS 1.0.0")
r.step("verifyAll on a fresh install", "Clean: 7 ok, and 2 ignored (the settings and the log).", cli("verifyAll", says=["7 ok, 2 ignored", "didn't check 2 files that ignore rules cover (2 from a package). Use " + BOTH, "Clean."]))
r.step("download EXES again", "Nothing to do, everything matches.", cli("download", "EXES", says="0 files updated"))
r.step("update EXES when it is already the latest", "Nothing to do, and it says so.", cli("update", "EXES", says=["already at the latest version", "0 files updated"]))
r.step("Release EXES 1.0.1 and update", "Only the client changed between the versions, so only that file is replaced. EXES keeps its layer.",
       hand("Create source/EXES/1.0.1", lambda: r.source("EXES", "1.0.1", {**exes1, CLIENT: b"MZ\0" + fake("client1b", 3050)})),
       *release("EXES", "1.0.1", exes_rules("1.0.0"), gui=""),
       cli("update", "EXES", says=["EXES: 1.0.0 -> 1.0.1", f"changed  {CLIENT}  [EXES 1.0.0 -> EXES 1.0.1]", "1 changed"]),
       remote=packed("EXES", "1.0.1") + "~ Packages.yaml", data=f"~ {CLIENT}", layers="COMMON 1.0.0 < EXES 1.0.1 < SETTINGS 1.0.0 < LOGS 1.0.0")

# ------------------------------------------------------------------------------------------
r.chapter = "3. Files changed by hand: stash or not"

r.step("Edit a texture by hand", "Same size, other bytes: verifyAll must still notice (exit code 3 = not clean).",
       hand(f"Overwrite {WALL} with other bytes of the same size", lambda: r.write(WALL, fake("mywall"), "by hand A")),
       cli("verifyAll", code=3, says=f"modified   {WALL}"), data=f"~ {WALL}")
r.step("resetAll, answer cancel", "It lists the file and asks. Nothing changes.",
       cli("resetAll", answer="c", code=1, says=[WALL, "You chose 'cancel'", "nothing was changed"]), has={WALL: "by hand A"})
r.step("resetAll, answer stash-unknown", "My texture moves to the stash, COMMON's comes back.",
       cli("resetAll", answer="s", says=["You chose 'stash-unknown'", "Stashed 1 file"]), data=f"~ {WALL}", stash=f"+ {WALL}", has={WALL: "COMMON 1.0.0"})
r.step("Edit it again, then resetAll, answer delete", "COMMON's file comes back and my second edit is gone for good: the stash still has only the first.",
       hand(f"Overwrite {WALL}", lambda: r.write(WALL, fake("mywall2"), "by hand B")), cli("resetAll", answer="d", says="You chose 'delete'"), has={WALL: "COMMON 1.0.0"})
r.step("Delete a file by hand", "verifyAll reports it as missing.", hand(f"Delete {FLOOR}", lambda: r.remove(FLOOR)),
       cli("verifyAll", code=3, says=f"missing    {FLOOR}"), data=f"- {FLOOR}")
r.step("resetAll brings it back", "No question, because nothing would be lost.",
       cli("resetAll", says=f"added    {FLOOR}  [COMMON 1.0.0, missing -> COMMON 1.0.0]"), data=f"+ {FLOOR}")
r.step("Empty a file by hand, then resetAll, answer stash-unknown", "An emptied file is modified like any other: it asks, and stashes the empty file.",
       hand(f"Make {STARTUP} empty", lambda: r.write(STARTUP, b"")), cli("verifyAll", code=3, says=f"modified   {STARTUP}"),
       cli("resetAll", answer="s", says=STARTUP), stash=f"+ {STARTUP}", has={STARTUP: "COMMON 1.0.0"})

COPY = "data/levels/eiffel/eiffel - Copy.n2"
SHOT, LOG2 = "data/screenshots/screenshot0.bmp", "RisingEagle.l00"


def extras():
    r.write("bin/notes.txt", b"my notes\r\n")
    r.write("bin/startup.tcl.bak", b"old startup\r\n")
    r.write("bin/broken.tcl", b"boom\r\n")
    r.write(COPY, fake("copy", 800))
    r.write(LOG2, b"log of the second client\r\n")
    r.write(SHOT, fake("shot", 1500))


r.step("Add six files by hand", "Three additions (the extra level file comes first, the .bak has a hint), one 'removable', and a log and a screenshot that are ignored.",
       hand("Create notes.txt, startup.tcl.bak, broken.tcl, 'eiffel - Copy.n2', RisingEagle.l00, screenshot0.bmp", extras),
       cli("verifyAll", code=3, says=[f"addition   {COPY}", "addition   bin/notes.txt", "Backup made by an editor", "removable  bin/broken.tcl", "4 ignored"]),
       data=f"+ bin/notes.txt; + bin/startup.tcl.bak; + bin/broken.tcl; + {COPY}; + {LOG2}; + {SHOT}")
r.step("resetAll, answer stash-unknown", "Of the 4 files, the three additions are stashed. broken.tcl is deleted without a stash. Log and screenshot stay, with a warning.",
       cli("resetAll", answer="s", says=["[s]tash-unknown (3), stash-[a]ll (4)", "Stashed 3 files", "left alone 2 files that ignore rules cover",
                                         "bin/broken.tcl  [no exact pkg, removable in COMMON 1.0.0 -> (none)]", "bin/notes.txt  [no exact pkg -> (none)]"]),
       data=f"- bin/notes.txt; - bin/startup.tcl.bak; - bin/broken.tcl; - {COPY}", stash=f"+ bin/notes.txt; + bin/startup.tcl.bak; + {COPY}")
r.new("Your note 26: 'removable' now names the package that has the rule. Files that no package knows at all just say 'no exact pkg'.")
r.step("Two of them again, answer stash-all", "Now broken.tcl is stashed too.",
       hand("Create notes.txt and broken.tcl", lambda: (r.write("bin/notes.txt", b"my notes 2\r\n"), r.write("bin/broken.tcl", b"boom 2\r\n"))),
       cli("resetAll", answer="a", says=["[s]tash-unknown (1), stash-[a]ll (2)", "Stashed 2 files"]), stash="+ bin/notes.txt; + bin/broken.tcl")
r.step("Only a removable file, answer delete", "stash-unknown isn't offered, because it would keep nothing.",
       hand("Create broken.tcl", lambda: r.write("bin/broken.tcl", b"boom 3\r\n")), cli("resetAll", answer="d", says="\nstash-[a]ll (1), [d]elete (1)"))
r.step("Edit two files, reset only one", "It shows both versions of the file. Only startup.tcl is stashed and restored, the texture stays edited.",
       hand(f"Edit {STARTUP} and {WALL}", lambda: (r.write(STARTUP, b"my startup\r\n"), r.write(WALL, fake("mywall3"), "by hand C"))),
       cli("reset", STARTUP, answer="s", says=["on disk:  12 B, crc32", "sha3", "different  [COMMON 1.0.0]"]), cli("verifyAll", code=3, says=f"modified   {WALL}"),
       data=f"~ {WALL}", stash=f"+ {STARTUP}", has={STARTUP: "COMMON 1.0.0", WALL: "by hand C"})
r.step("Repeat the download to repair a package", "download COMMON works as a repair: it asks about the texture and restores it.",
       cli("download", "COMMON", answer="d"), data=f"~ {WALL}", has={WALL: "COMMON 1.0.0"})
r.step("reset with a typo, and a file no package has", "Both refused. The typo shows 'not found' and the most similar name. The other shows its size and hashes.",
       cli("reset", "bin/startpu.tcl", code=1, says=["on disk:  not found", "did you mean:  bin/startup.tcl"]),
       cli("reset", LOG2, code=1, says=["on disk:  26 B, crc32", "package:  none has it"]))
r.step("Mistype a package, a command and an option", "Each says what was probably meant. Exit code 2 = wrong usage.",
       cli("download", "COMON", code=1, says="did you mean COMMON?"), cli("resetal", code=2, says="did you mean resetAll?"), cli("resetAll", "--ignord", code=2, says="did you mean --ignored?"))

# ------------------------------------------------------------------------------------------
r.chapter = "4. Settings: ignore and onlyIfNotExist"

r.step("Change the settings", "Still clean, because the file is ignored. With either option it is reported.",
       hand(f"Edit {CFG}", lambda: r.write(CFG, b"volume=9 (mine)\r\n")), cli("verifyAll", says=["(2 from a package). Use " + BOTH, "Clean."]),
       cli("verifyAll", "--with-downloaded-ignored", code=3, says=[f"modified   {CFG}", "1 file need"]),
       cli("verifyAll", "--ignored", code=3, says=[f"modified   {CFG}", f"addition   {LOG2}", f"addition   {SHOT}", "3 files need"]), data=f"~ {CFG}")
r.new("Every message about ignored files now names both options. verifyAll --ignored is added here to compare: it also reports files that no package has.")
r.step("resetAll", "Leaves the settings, log and screenshot alone, and warns about them.",
       cli("resetAll", says=["0 files updated", "left alone 3 files that ignore rules cover", "(1 from a package). Use " + BOTH]))
r.new("The warning names both options.")
r.step("Release SETTINGS 1.1.0 with onlyIfNotExist: true, then update", "The version changes, my settings don't, and it says why.",
       hand("Create source/SETTINGS/1.1.0", lambda: r.source("SETTINGS", "1.1.0", {CFG: b"volume=2\r\n"})),
       *release("SETTINGS", "1.1.0", SETTINGS_RULES, once=[CFG]),
       cli("update", "SETTINGS", says=["SETTINGS: 1.0.0 -> 1.1.0", f"kept     {CFG}", "onlyIfNotExist in SETTINGS 1.1.0", "0 files updated, 1 kept"]),
       remote=packed("SETTINGS", "1.1.0") + "~ Packages.yaml", layers="COMMON 1.0.0 < EXES 1.0.1 < SETTINGS 1.1.0 < LOGS 1.0.0")
r.step("SETTINGS 1.2.0 without onlyIfNotExist, answer cancel", "Still ignored, but updates don't look at ignore: it wants to replace my settings, so it asks. After cancel not even the version changes.",
       hand("Create source/SETTINGS/1.2.0", lambda: r.source("SETTINGS", "1.2.0", {CFG: b"volume=3\r\n"})), *release("SETTINGS", "1.2.0", SETTINGS_RULES),
       cli("update", "SETTINGS", answer="c", code=1, says=f"ignored          17 B  {CFG}"), remote=packed("SETTINGS", "1.2.0") + "~ Packages.yaml")
r.step("The same update, answer stash-all", "My settings are stashed and the new default is installed.",
       cli("update", "SETTINGS", answer="a", says="1 changed"), data=f"~ {CFG}", stash=f"+ {CFG}", layers="COMMON 1.0.0 < EXES 1.0.1 < SETTINGS 1.2.0 < LOGS 1.0.0", has={CFG: "SETTINGS 1.2.0"})
r.step("Edit the settings and reset them by name, answer stash-all", "Asking for this file by name does restore it.",
       hand(f"Edit {CFG}", lambda: r.write(CFG, b"volume=8 (mine)\r\n")), cli("reset", CFG, answer="a"), stash=f"+ {CFG}", has={CFG: "SETTINGS 1.2.0"})
r.step("Delete the settings by hand", "Counts as clean, but --with-downloaded-ignored reports it as missing.",
       hand(f"Delete {CFG}", lambda: r.remove(CFG)), cli("verifyAll", says="Clean."),
       cli("verifyAll", "--with-downloaded-ignored", code=3, says=f"missing    {CFG}"), data=f"- {CFG}")
r.step("resetAll", "Leaves it missing, with a warning.", cli("resetAll", says=["0 files updated", "(1 from a package). Use " + BOTH]))
r.step("resetAll --with-downloaded-ignored", "The default comes back. The log and screenshot the game made stay, no package has them.",
       cli("resetAll", "--with-downloaded-ignored", says=["1 added", "left alone 2 files that ignore rules cover"]), data=f"+ {CFG}", has={CFG: "SETTINGS 1.2.0"})
r.step("Edit the settings, then resetAll --ignored, answer stash-all", "All ignored files are included: the settings go back to the original, the log and screenshot are removed. All three are stashed.",
       hand(f"Edit {CFG}", lambda: r.write(CFG, b"volume=7 (mine)\r\n")), cli("resetAll", "--ignored", answer="a", says=["stash-[a]ll (3)", "Stashed 3 files", f"{SHOT}  [no exact pkg, ignored in LOGS 1.0.0 -> (none)]",
                                                                                                                       f"{CFG}  [SETTINGS 1.2.0, changed by hand, ignored in SETTINGS 1.2.0 -> SETTINGS 1.2.0]"]),
       data=f"- {LOG2}; - {SHOT}", stash=f"+ {CFG}; + {LOG2}; + {SHOT}", has={CFG: "SETTINGS 1.2.0"})
r.new("Your note 42. The settings are in a package and ignored too, so that line says both.")

# ------------------------------------------------------------------------------------------
r.chapter = "5. The life of one file: motd.txt"

BASE = "COMMON 1.0.0 < EXES 1.0.1 < SETTINGS 1.2.0 < LOGS 1.0.0 < MOTD "
motds = {"1.0.0": b"hello", "1.1.0": b"hello again", "1.2.0": None, "1.3.0": b"I am back", "1.4.0": b"changed in 1.4",
         "1.5.0": b"changed in 1.5", "1.6.0": b"changed in 1.6", "1.7.0": b"changed in 1.7", "1.8.0": b"changed in 1.8", "1.9.0": None}


def motd_sources():
    for v, c in motds.items():
        r.source("MOTD", v, {RULES: b"be nice\r\n", **({MOTD: c + b"\r\n"} if c else {})})


r.step("Create ten versions of a small package", "1.0 has motd.txt, 1.1 changes it, 1.2 drops it, 1.3 adds it again, 1.4 to 1.8 change it, 1.9 drops it. It is ignored in 1.5 to 1.8, and onlyIfNotExist in 1.7 and 1.8.",
       hand("Create source/MOTD/1.0.0 to 1.9.0", motd_sources))
r.step("Release all ten", "Ten version folders.",
       *[a for v in motds for a in release("MOTD", v, MOTD_IGNORE if "1.5.0" <= v <= "1.8.0" else "", UTIL, [MOTD] if v in ("1.7.0", "1.8.0") else [])],
       remote="".join(packed("MOTD", v) for v in motds) + "~ Packages.yaml")
r.step("1.0: added", "motd.txt appears.", cli("download", "MOTD", "1.0.0"), data=f"+ {MOTD}; + {RULES}", layers=BASE + "1.0.0")
r.step("1.1: changed", "Replaced without a question, because I didn't touch it.", cli("download", "MOTD", "1.1.0"), data=f"~ {MOTD}", layers=BASE + "1.1.0", has={MOTD: "MOTD 1.1.0"})
r.step("1.2: removed", "motd.txt is deleted, because MOTD 1.2.0 no longer has it.",
       cli("download", "MOTD", "1.2.0", says=f"deleted  {MOTD}  [MOTD 1.1.0 -> (none)]"), data=f"- {MOTD}", layers=BASE + "1.2.0")
r.step("I create my own motd.txt", "Now it's an addition: no installed package has it.",
       hand(f"Create {MOTD}", lambda: r.write(MOTD, b"my own message\r\n")), cli("verifyAll", code=3, says=f"addition   {MOTD}"), data=f"+ {MOTD}")
r.step("1.3: added again, but mine is in the way. Answer cancel", "It asks. After cancel nothing changes, not even the version.",
       cli("download", "MOTD", "1.3.0", answer="c", code=1, says=MOTD))
r.step("1.3 again, answer stash-unknown", "Mine goes to the stash, the package's file is installed.",
       cli("download", "MOTD", "1.3.0", answer="s", says="no exact pkg -> MOTD 1.3.0"), data=f"~ {MOTD}", stash=f"+ {MOTD}", layers=BASE + "1.3.0", has={MOTD: "MOTD 1.3.0"})
r.step("I edit it, then 1.4 changes it. Answer delete", "It asks, then my edit is lost and 1.4 is installed.",
       hand(f"Edit {MOTD}", lambda: r.write(MOTD, b"my edit of 1.3\r\n")), cli("download", "MOTD", "1.4.0", answer="d", says="MOTD 1.3.0, changed by hand -> MOTD 1.4.0"),
       data=f"~ {MOTD}", layers=BASE + "1.4.0", has={MOTD: "MOTD 1.4.0"})
r.step("1.5: changed and ignored from now on", "Replaced without a question: updates don't look at ignore, and I didn't edit it.",
       cli("download", "MOTD", "1.5.0"), cli("verifyAll", says="Clean."), data=f"~ {MOTD}", layers=BASE + "1.5.0", has={MOTD: "MOTD 1.5.0"})
r.step("I edit it, then 1.6 changes it. Answer stash-all", "It asks, because my edit would be lost, then 1.6 is installed.",
       hand(f"Edit {MOTD}", lambda: r.write(MOTD, b"my edit of 1.5\r\n")), cli("download", "MOTD", "1.6.0", answer="a"),
       data=f"~ {MOTD}", stash=f"+ {MOTD}", layers=BASE + "1.6.0", has={MOTD: "MOTD 1.6.0"})
r.step("1.7: changed, with onlyIfNotExist: true", "Keeps the text of 1.6, even though I never edited it.",
       cli("download", "MOTD", "1.7.0", says=["0 files updated, 1 kept", "onlyIfNotExist in MOTD 1.7.0"]), cli("verifyAll", says="Clean."), layers=BASE + "1.7.0", has={MOTD: "MOTD 1.6.0"})
r.step("reset motd.txt, answer delete", "This is how to get the text of 1.7. It asks, because the 1.6 text isn't in any installed version any more.",
       cli("reset", MOTD, answer="d"), data=f"~ {MOTD}", has={MOTD: "MOTD 1.7.0"})
r.step("I edit it, then 1.8 changes it", "No question and no change, because of onlyIfNotExist.",
       hand(f"Edit {MOTD}", lambda: r.write(MOTD, b"mine forever\r\n")), cli("download", "MOTD", "1.8.0", says="1 kept"), data=f"~ {MOTD}", layers=BASE + "1.8.0", has={MOTD: "by hand"})
r.step("1.9: removed, and no longer ignored. Answer stash-all", "The package drops the file, so mine would be deleted: it asks first.",
       cli("update", "MOTD", answer="a"), data=f"- {MOTD}", stash=f"+ {MOTD}", layers=BASE + "1.9.0")
r.step("Back to 1.0", "Going to an older version works the same way.", cli("download", "MOTD", "1.0.0"), data=f"+ {MOTD}", layers=BASE + "1.0.0", has={MOTD: "MOTD 1.0.0"})
r.step("top", "Shows the top layer and what pop would do. Changes nothing.",
       cli("top", says=["Top layer: MOTD 1.0.0, 2 files", "Below it:  LOGS 1.0.0", f"deleted  {MOTD}", "2 deleted"]))
r.step("pop, answer cancel, then yes", "Shows the same as top and always asks. After yes both files of MOTD go.",
       cli("pop", answer="c", code=1, says=["Top layer: MOTD 1.0.0", "nothing was changed"]), cli("pop", answer="y", says=["You chose 'yes'", "MOTD: 1.0.0 -> (none)"]),
       data=f"- {MOTD}; - {RULES}", layers=BASE[:-len(" < MOTD ")])

# ------------------------------------------------------------------------------------------
r.chapter = "6. Layers: a mod on top"

L1 = "COMMON 1.0.0 < EXES 1.0.1 < SETTINGS 1.2.0 < LOGS 1.0.0"
r.step("download CUSTOM-walls", "It replaces COMMON's wall.dds without a question (that file isn't lost, COMMON has it) and adds neon.dds.",
       cli("download", "CUSTOM-walls", says=f"changed  {WALL}  [COMMON 1.0.0 -> CUSTOM-walls 1.0.0]"), data=f"~ {WALL}; + {NEON}", layers=L1 + " < CUSTOM-walls 1.0.0", has={WALL: "CUSTOM-walls 1.0.0"})
r.step("verifyAll and verify COMMON", "Both clean. For verifyAll the texture is ok, counted as an overlap. Seen from COMMON it is shadowed, which is a warning.",
       cli("verifyAll", says=["\n8 ok (1 overlap), 2 ignored\nClean."]),
       cli("verify", "COMMON", says=[f"shadowed   {WALL}  [Warning: the file of CUSTOM-walls is used instead]", "\n3 ok, 0 ignored, 1 shadowed\nClean."]))
r.new("Your notes 62 and 82: overlaps are part of ok, so they are only counted. Shadowed files are listed as a warning, and only when you check one package.")


def second():
    r.source("COMMON", "1.1.0", {WALL: fake("wall2"), FLOOR: fake("floor"), LEVEL: fake("level", 800), ROOF: fake("roof", 700)})
    r.source("EXES", "1.1.0", {CLIENT: b"MZ\0" + fake("client2", 3100), SERVER: b"MZ\0" + fake("server", 3000)})


r.step("Release COMMON 1.1.0 and EXES 1.1.0", "COMMON changes wall.dds, adds roof.dds and drops startup.tcl. EXES changes the client and now needs COMMON 1.1.0.",
       hand("Create source/COMMON/1.1.0 and source/EXES/1.1.0", second),
       *release("COMMON", "1.1.0", COMMON_RULES), *release("EXES", "1.1.0", exes_rules("1.1.0"), gui=""),
       remote=packed("COMMON", "1.1.0") + packed("EXES", "1.1.0") + "~ Packages.yaml")
L2 = "COMMON 1.1.0 < EXES 1.1.0 < SETTINGS 1.2.0 < LOGS 1.0.0"
r.step("update EXES", "COMMON moves along because EXES needs it. All layers keep their place, and the mod's wall.dds isn't touched. Every file is listed with the reason.",
       cli("update", "EXES", says=["COMMON: 1.0.0 -> 1.1.0", "EXES: 1.0.1 -> 1.1.0", f"deleted  {STARTUP}  [COMMON 1.0.0 -> (none)]", f"added    {ROOF}  [(none) -> COMMON 1.1.0]", f"changed  {CLIENT}  [EXES 1.0.1 -> EXES 1.1.0]"]),
       data=f"~ {CLIENT}; + {ROOF}; - {STARTUP}", layers=L2 + " < CUSTOM-walls 1.0.0", has={WALL: "CUSTOM-walls 1.0.0", CLIENT: "EXES 1.1.0"})
r.step("Release COMMON 2.0.0, then update COMMON", "Refused: EXES allows COMMON only up to 1.9.9. Nothing changes.",
       hand("Create source/COMMON/2.0.0", lambda: r.source("COMMON", "2.0.0", {WALL: fake("wall3")})), *release("COMMON", "2.0.0"),
       cli("update", "COMMON", code=1, says="EXES 1.1.0 needs COMMON >= 1.1.0 and <= 1.9.9, so COMMON 2.0.0 can't be installed"), remote=packed("COMMON", "2.0.0") + "~ Packages.yaml")
r.step("delete COMMON", "Refused: EXES needs it.", cli("delete", "COMMON", code=1, says="EXES needs COMMON"))
r.step("Edit the mod's texture, then pop. Answer cancel", "It asks about the edited file; neon.dds isn't edited, so it isn't listed as lost.",
       hand(f"Edit {WALL}", lambda: r.write(WALL, fake("mywall4", 2500), "by hand D")), cli("pop", answer="c", code=1, says=WALL), data=f"~ {WALL}")
r.step("pop, answer stash-unknown", "The mod goes, and COMMON's NEW wall (1.1.0) appears for the first time.",
       cli("pop", answer="s"), data=f"~ {WALL}; - {NEON}", stash=f"+ {WALL}", layers=L2, has={WALL: "COMMON 1.1.0"})


def play():
    r.write(LOG, b"game started\r\n")
    r.write(LOG2, b"second client\r\n")
    r.write(SHOT, fake("shot", 1500))


r.step("Play, then delete LOGS", "The game wrote three ignored files. They stay, with a warning; only the empty .keep goes. Nobody ignores the three any more, so they are additions now.",
       hand("Write to RisingEagle.log, create RisingEagle.l00 and screenshot0.bmp", play),
       cli("delete", "LOGS", says=["left alone 3 files that ignore rules cover", "(1 from a package). Use " + BOTH]), cli("verifyAll", code=3, says=[f"addition   {LOG}", f"addition   {LOG2}", f"addition   {SHOT}"]),
       data=f"~ {LOG}; + {LOG2}; + {SHOT}; - {KEEP}", layers="COMMON 1.1.0 < EXES 1.1.0 < SETTINGS 1.2.0")
r.step("download LOGS again", "All three are ignored again. My log isn't replaced, because of onlyIfNotExist.", cli("download", "LOGS", says=f"kept     {LOG}"), cli("verifyAll", says="Clean."),
       data=f"+ {KEEP}", layers=L2)
r.step("delete LOGS --with-downloaded-ignored, answer stash-all", "Also takes RisingEagle.log, which the package shipped. The other two stay.",
       cli("delete", "LOGS", "--with-downloaded-ignored", answer="a", says="left alone 2 files that ignore rules cover"), data=f"- {LOG}; - {KEEP}", stash=f"+ {LOG}", layers="COMMON 1.1.0 < EXES 1.1.0 < SETTINGS 1.2.0")
r.step("download LOGS, then delete LOGS --ignored, answer stash-all", "Takes everything the package shipped or ignored.",
       cli("download", "LOGS"), cli("delete", "LOGS", "--ignored", answer="a", says="stash-[a]ll (2)"), cli("verifyAll", says="Clean."),
       data=f"- {LOG2}; - {SHOT}", stash=f"+ {LOG2}; + {SHOT}")
r.step("download LOGS again", "Back to normal, with empty files.", cli("download", "LOGS"), cli("verifyAll", says="Clean."), data=f"+ {LOG}; + {KEEP}", layers=L2)
L3 = "COMMON 1.1.0 < EXES 1.1.0 < LOGS 1.0.0 < SETTINGS 1.2.0"
r.step("delete SETTINGS, a middle layer, and put it back", "It goes from the middle without a question (unchanged default), then returns on top.",
       cli("delete", "SETTINGS"), cli("download", "SETTINGS"), layers=L3)

# ------------------------------------------------------------------------------------------
r.chapter = "7. When things go wrong"

ZIP = REMOTE / "pkgs/EXES/1.1.0/files.zip"
good_zip = ZIP.read_bytes()
r.step("A damaged zip on the remote", "The client EXE is missing and the zip has one wrong byte. resetAll refuses the download and changes nothing.",
       hand(f"Delete {CLIENT}, and flip one byte in the middle of the EXES 1.1.0 zip",
            lambda: (r.remove(CLIENT), ZIP.write_bytes(good_zip[:3000] + bytes([good_zip[3000] ^ 1]) + good_zip[3001:]))),
       cli("resetAll", code=1, says="sha3 doesn't match"), data=f"- {CLIENT}", remote="~ pkgs/EXES/1.1.0/files.zip")
r.step("The zip is repaired", "resetAll works now.", hand("Put the good zip back", lambda: ZIP.write_bytes(good_zip)), cli("resetAll"),
       data=f"+ {CLIENT}", remote="~ pkgs/EXES/1.1.0/files.zip")
r.step("A manifest is changed without publishing", "Its hash no longer matches Packages.yaml, so the download is refused.",
       hand("Add a comment to the manifest of CUSTOM-walls", lambda: r.rules("CUSTOM-walls", "1.0.0", "# sneaky\n")),
       cli("download", "CUSTOM-walls", code=1, says="doesn't match the sha3 in Packages.yaml"), remote="~ pkgs/CUSTOM-walls/1.0.0/manifest.yaml")
L4 = L3 + " < CUSTOM-walls 1.0.0"
r.step("publish it again, then download", "Now it is accepted. The mod is installed on top.",
       cli("publish", "CUSTOM-walls", "1.0.0"), cli("download", "CUSTOM-walls"), remote="~ Packages.yaml", data=f"~ {WALL}; + {NEON}", layers=L4)
if os.name == "nt":
    held = []
    r.step("Reset while the game is running", "Rising2.exe is in use, so the command stops before changing anything (roof.dds stays edited too).",
           hand(f"Edit {CLIENT} and {ROOF}, and keep the EXE open", lambda: (r.write(CLIENT, b"MZ my patch\r\n"), r.write(ROOF, fake("myroof", 700), "by hand E"),
                                                                             held.append(open(TARGET / DATA / CLIENT, "rb")))),
           cli("resetAll", "--dirty=stash-unknown", code=1, says="is the game running?"), hand("Close the game", lambda: held.pop().close()),
           data=f"~ {CLIENT}; ~ {ROOF}")
    r.step("The same after closing it", "Both edits go to the stash.", cli("resetAll", "--dirty=stash-unknown"), data=f"~ {CLIENT}; ~ {ROOF}",
           stash=f"+ {CLIENT}; + {ROOF}", has={CLIENT: "EXES 1.1.0", ROOF: "COMMON 1.1.0"})
everything = [WALL, FLOOR, ROOF, NEON, LEVEL, CLIENT, SERVER, CFG, LOG, KEEP]
r.step("Delete the whole game folder by hand", "Everything is missing. Ignored files (settings, log) aren't reported.",
       hand("Delete Rising2-data", lambda: shutil.rmtree(TARGET / DATA)), cli("verifyAll", code=3, says=f"missing    {CLIENT}"),
       data="; ".join("- " + p for p in everything))
r.step("resetAll", "All package files are back, except the two ignored ones, with a warning.", cli("resetAll", says=["8 added", "left alone 2 files that ignore rules cover"]), cli("verifyAll", says="\n8 ok (1 overlap), 2 ignored\nClean."),
       data="; ".join("+ " + p for p in everything if p not in (CFG, LOG)))
r.new("Your note 82: overlap means that two packages have the same path. The latest layer is the one used, so it is part of ok and no longer listed.")
r.step("resetAll --with-downloaded-ignored", "Now the settings and the log are back too.", cli("resetAll", "--with-downloaded-ignored", says="2 added"), data=f"+ {CFG}; + {LOG}")
r.step("Delete .r2pkg by hand", "The tool forgets what is installed: now every file is an addition.",
       hand("Delete .r2pkg", lambda: shutil.rmtree(TARGET / ".r2pkg")), cli("verifyAll", code=3, says=f"addition   {CLIENT}"), layers="")
r.step("downloadTree EXES again, answer stash-unknown", "Files that already match are kept. Only the mod's wall.dds differs from COMMON's, so it asks about that one.",
       cli("downloadTree", "EXES", answer="s", says=WALL), data=f"~ {WALL}", stash=f"+ {WALL}", layers="COMMON 1.1.0 < EXES 1.1.0", has={WALL: "COMMON 1.1.0"})
r.step("Install the other three again", "Back to normal, without a question.", cli("download", "LOGS"), cli("download", "SETTINGS"), cli("download", "CUSTOM-walls"),
       cli("verifyAll", says="Clean."), data=f"~ {WALL}", layers=L4)

# ------------------------------------------------------------------------------------------
r.chapter = "8. Clear"

SHOT1 = "data/screenshots/screenshot1.bmp"
r.step("Play a bit, then clear. Answer cancel", "It lists everything that no package has: my settings, log, screenshot and notes. Only notes.txt is 'unknown'. Nothing changes.",
       hand("Edit the settings and write to the log; add a screenshot and notes.txt",
            lambda: (r.write(CFG, b"volume=7 (mine)\r\n"), r.write(LOG, b"game started\r\n"), r.write(SHOT1, fake("shot1", 900)), r.write("notes.txt", b"todo\r\n"))),
       cli("clear", answer="c", code=1, says=[CFG, LOG, SHOT1, "notes.txt", "[s]tash-unknown (1), stash-[a]ll (4)"]),
       data=f"~ {CFG}; ~ {LOG}; + {SHOT1}; + notes.txt")
r.step("clear, answer stash-all", "All four files are stashed, the game folder is empty and there are no layers.", cli("clear", answer="a", says="Stashed 4 files"),
       data="; ".join("- " + p for p in everything + [SHOT1, "notes.txt"]), stash=f"+ {CFG}; + {LOG}; + {SHOT1}; + notes.txt", layers="")
r.step("verifyAll, top and pop with nothing installed", "Clean, and nothing to pop.", cli("verifyAll", says="Clean."), cli("top", code=1, says="nothing is installed"), cli("pop", code=1, says="nothing is installed"))
r.step("Start over: downloadTree EXES", "A clean install of the latest versions that fit: COMMON 1.1.0, not 2.0.0.", cli("downloadTree", "EXES"),
       data="; ".join("+ " + p for p in [WALL, FLOOR, ROOF, LEVEL, CLIENT, SERVER]), layers="COMMON 1.1.0 < EXES 1.1.0")
r.step("clear with nothing to lose, answer yes", "It still asks for confirmation, then empties the folder. No new stash.", cli("clear", answer="y", says="No changed or added files would be lost"),
       data="; ".join("- " + p for p in [WALL, FLOOR, ROOF, LEVEL, CLIENT, SERVER]), layers="")
gone = [p for p in r.last["target"] if p.startswith("stash/") and r.last["target"][p] is not None]
r.step("clearStash, answer cancel", "Shows every stash with its number of files, and asks. Nothing changes.",
       cli("clearStash", answer="c", code=1, says=[f"[d]elete {len(gone)} files for good", "nothing was changed"]))
r.step("clearStash, answer delete", "All stashes are deleted.", cli("clearStash", answer="d", says=f"Deleted {len(gone)} files from the stash"),
       cli("clearStash", says="The stash is empty."), stash="; ".join("- " + p.split("/", 2)[2] for p in gone))

INTRO = """<p>One long run of the real <code>r2pkg</code>, after your notes on test batch 2. Every step continues from the one before,
and shows the folders right after it. All files are fake. The steps have the same numbers as in batch 2.</p><ul>
<li><b>source</b>: folders the packages are made from (shown only when it changes)</li>
<li><b>remote</b>: the package store, here a local folder instead of S3</li>
<li><b>target</b>: the player's side. The game is in <code>Rising2-data</code>; <code>.r2pkg</code> and <code>stash</code> are next to it</li></ul>
<p>After a file name: its first line or size, and in <b>[brackets]</b> where that content comes from, e.g. <code>[COMMON 1.0.0]</code> or <code>[by hand]</code>.
A deleted file is shown once, in the step that deleted it. Each step's expectation was written before the run and is checked file by file:
any other change would mark the step red.</p>"""
sys.exit(r.write_html(HERE / "v1_test3_batch.html", "PackageManager v1, test batch 3", INTRO) > 0)

"""Version 1, test batch 1: one long timeline. No real game files.

    docker build --output dist .          (in PackageManager/)
    python report/v1_test1_batch.py       writes report/v1_test1_batch.html
"""
import os, shutil, sys
from snapshots import DATA, HERE, REMOTE, TARGET, Run, fake

r = Run()
cli = lambda *a, **k: lambda: r.cli(*a, **k)
hand = lambda text, fn: lambda: r.hand(text, fn)


def packed(pkg, ver):
    return f"+ pkgs/{pkg}/{ver}/manifest.yaml; + pkgs/{pkg}/{ver}/files.zip; "


def release(pkg, ver, rules=""):
    """pack, edit the manifest, publish"""
    out = [cli("pack", str(HERE / "source" / pkg / ver), pkg, ver)]
    if rules:
        out.append(hand(f"Edit the manifest of {pkg} {ver}, add:\n{rules}", lambda: r.rules(pkg, ver, rules)))
    return out + [cli("publish", pkg, ver)]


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
r.step("pack COMMON", "Only the zip and the manifest. No Packages.yaml yet, so players can't see it.",
       cli("pack", str(HERE / "source/COMMON/1.0.0"), "COMMON", "1.0.0"), remote=packed("COMMON", "1.0.0"))
r.step("pack the same version again", "Refused, so rules written by hand aren't lost.",
       cli("pack", str(HERE / "source/COMMON/1.0.0"), "COMMON", "1.0.0", code=1, says="already exists"))
r.step("Publish EXES before the package it needs", "pack works, publish is refused: COMMON isn't published yet. No Packages.yaml.",
       *release("EXES", "1.0.0", exes_rules("1.0.0"))[:2], cli("publish", "EXES", "1.0.0", code=1, says="isn't published there yet"),
       remote=packed("EXES", "1.0.0"))
r.step("Add rules to COMMON by hand", "Only its manifest changes.",
       hand(f"Edit the manifest of COMMON 1.0.0, add:\n{COMMON_RULES}", lambda: r.rules("COMMON", "1.0.0", COMMON_RULES)),
       remote="~ pkgs/COMMON/1.0.0/manifest.yaml")
r.step("publish COMMON, then EXES", "Packages.yaml appears with both.",
       cli("publish", "COMMON", "1.0.0"), cli("publish", "EXES", "1.0.0"), remote="+ Packages.yaml")


def typo():
    r.rules("SETTINGS", "1.0.0", SETTINGS_RULES.replace("ignore:", "ignores:"))


def fix_typo():
    p = REMOTE / "pkgs/SETTINGS/1.0.0/manifest.yaml"
    p.write_bytes(p.read_bytes().replace(b"\nignores:", b"\nignore:"))


r.step("publish SETTINGS with a typo in a rule", "Refused, because of the unknown word 'ignores'. Packages.yaml doesn't change.",
       cli("pack", str(HERE / "source/SETTINGS/1.0.0"), "SETTINGS", "1.0.0"),
       hand("Edit the manifest, but write 'ignores:' instead of 'ignore:'", typo),
       cli("publish", "SETTINGS", "1.0.0", code=1, says="ignores"), remote=packed("SETTINGS", "1.0.0"))
r.step("Fix the typo and publish", "SETTINGS is added to Packages.yaml.", hand("Change 'ignores:' to 'ignore:'", fix_typo),
       cli("publish", "SETTINGS", "1.0.0"), remote="~ pkgs/SETTINGS/1.0.0/manifest.yaml; ~ Packages.yaml")
r.step("Release LOGS and CUSTOM-walls", "Two more packages. LOGS holds only empty files.",
       *release("LOGS", "1.0.0", LOGS_RULES), *release("CUSTOM-walls", "1.0.0"),
       remote=packed("LOGS", "1.0.0") + packed("CUSTOM-walls", "1.0.0") + "~ Packages.yaml")

# ------------------------------------------------------------------------------------------
r.chapter = "2. Installing"

r.step("downloadManifest", "Lists five packages. Nothing changes on disk.", cli("downloadManifest", says=["COMMON", "CUSTOM-walls", "LOGS"]))
r.step("download EXES without what it needs", "Refused: COMMON isn't installed.", cli("download", "EXES", code=1, says="downloadTree gets it too"))
r.step("downloadTree EXES", "COMMON and EXES are installed, COMMON below.", cli("downloadTree", "EXES"),
       data="; ".join("+ " + p for p in [*common1, *exes1]), layers="COMMON 1.0.0 < EXES 1.0.0")
r.step("download SETTINGS and LOGS", "The settings file, an empty log and the screenshots folder.",
       cli("download", "SETTINGS"), cli("download", "LOGS"), data=f"+ {CFG}; + {LOG}; + {KEEP}",
       layers="COMMON 1.0.0 < EXES 1.0.0 < SETTINGS 1.0.0 < LOGS 1.0.0")
r.step("verifyAll on a fresh install", "Clean: 7 ok, and 2 ignored (the settings and the log).", cli("verifyAll", says=["7 ok, 2 ignored", "Clean."]))
r.step("download EXES again", "Nothing to do, everything matches.", cli("download", "EXES"))

# ------------------------------------------------------------------------------------------
r.chapter = "3. Files changed by hand: stash or not"

r.step("Edit a texture by hand", "Same size, other bytes: verifyAll must still notice (exit code 3 = not clean).",
       hand(f"Overwrite {WALL} with other bytes of the same size", lambda: r.write(WALL, fake("mywall"), "by hand A")),
       cli("verifyAll", code=3, says=f"modified   {WALL}"), data=f"~ {WALL}")
r.step("resetAll, answer cancel", "It lists the file and asks. Nothing changes.",
       cli("resetAll", answer="c", code=1, says=[WALL, "nothing was changed"]), has={WALL: "by hand A"})
r.step("resetAll, answer stash", "My texture moves to the stash, COMMON's comes back.",
       cli("resetAll", answer="s"), data=f"~ {WALL}", stash=f"+ {WALL}", has={WALL: "COMMON 1.0.0"})
r.step("Edit it again", "Changed again.", hand(f"Overwrite {WALL}", lambda: r.write(WALL, fake("mywall2"), "by hand B")),
       data=f"~ {WALL}")
r.step("resetAll, answer delete (no stash)", "COMMON's file comes back and my second edit is gone for good: the stash still has only the first.",
       cli("resetAll", answer="d"), data=f"~ {WALL}", has={WALL: "COMMON 1.0.0"})
r.notice("Answering delete loses the edit for good. There is no second question and no automatic stash.", WALL)
r.step("Delete a file by hand", "verifyAll reports it as missing.", hand(f"Delete {FLOOR}", lambda: r.remove(FLOOR)),
       cli("verifyAll", code=3, says=f"missing    {FLOOR}"), data=f"- {FLOOR}")
r.step("resetAll brings it back", "No question, because nothing would be lost.", cli("resetAll"), data=f"+ {FLOOR}")
r.step("Empty a file by hand, then resetAll", "An empty file has nothing to lose, so no question.",
       hand(f"Make {STARTUP} empty", lambda: r.write(STARTUP, b"")), cli("verifyAll", code=3, says=f"modified   {STARTUP}"), cli("resetAll"),
       has={STARTUP: "COMMON 1.0.0"})
r.notice("A file you emptied yourself is restored without asking, because an empty file is treated as nothing to lose.", STARTUP)

COPY = "data/levels/eiffel/eiffel - Copy.n2"


def extras():
    r.write("bin/notes.txt", b"my notes\r\n")
    r.write("bin/startup.tcl.bak", b"old startup\r\n")
    r.write("bin/broken.tcl", b"boom\r\n")
    r.write(COPY, fake("copy", 800))
    r.write("RisingEagle.l00", b"log of the second client\r\n")
    r.write("data/screenshots/screenshot0.bmp", fake("shot", 1500))


r.step("Add six files by hand", "Three additions (the extra level file comes first, the .bak has a hint), one 'removable', and a log and a screenshot that are ignored.",
       hand("Create notes.txt, startup.tcl.bak, broken.tcl, 'eiffel - Copy.n2', RisingEagle.l00, screenshot0.bmp", extras),
       cli("verifyAll", code=3, says=[f"addition   {COPY}", "addition   bin/notes.txt", "Backup made by an editor", "removable  bin/broken.tcl", "4 ignored"]),
       data=f"+ bin/notes.txt; + bin/startup.tcl.bak; + bin/broken.tcl; + {COPY}; + RisingEagle.l00; + data/screenshots/screenshot0.bmp")
r.step("resetAll, answer stash", "The three additions move to the stash. broken.tcl is deleted without a stash (remove rule). Log and screenshot stay.",
       cli("resetAll", answer="s"), data=f"- bin/notes.txt; - bin/startup.tcl.bak; - bin/broken.tcl; - {COPY}",
       stash=f"+ bin/notes.txt; + bin/startup.tcl.bak; + {COPY}")
r.notice("broken.tcl matches a 'remove' rule, so it is deleted without a stash, even though I answered stash. A wrong rule in a package could delete a player's file this way.", "bin/broken.tcl")
r.step("Edit two files, reset only one", "Only startup.tcl is stashed and restored. The texture stays edited.",
       hand(f"Edit {STARTUP} and {WALL}", lambda: (r.write(STARTUP, b"my startup\r\n"), r.write(WALL, fake("mywall3"), "by hand C"))),
       cli("reset", STARTUP, answer="s"), cli("verifyAll", code=3, says=f"modified   {WALL}"),
       data=f"~ {WALL}", stash=f"+ {STARTUP}", has={STARTUP: "COMMON 1.0.0", WALL: "by hand C"})
r.step("Repeat the download to repair a package", "download COMMON works as a repair: it asks about the texture and restores it.",
       cli("download", "COMMON", answer="d"), data=f"~ {WALL}", has={WALL: "COMMON 1.0.0"})
r.step("reset a file no package has", "Refused.", cli("reset", "bin/nothing.txt", code=1, says="no installed package has"))

# ------------------------------------------------------------------------------------------
r.chapter = "4. Settings: files that belong to the player"

r.step("Change the settings", "Still clean, because the file is ignored.",
       hand(f"Edit {CFG}", lambda: r.write(CFG, b"volume=9 (mine)\r\n")), cli("verifyAll", says="Clean."), data=f"~ {CFG}")
r.step("resetAll", "Leaves the settings alone.", cli("resetAll"))
r.step("Release SETTINGS 1.1.0 with a new default", "The new version is on the remote.",
       hand("Create source/SETTINGS/1.1.0", lambda: r.source("SETTINGS", "1.1.0", {CFG: b"volume=2\r\n"})),
       *release("SETTINGS", "1.1.0", SETTINGS_RULES), remote=packed("SETTINGS", "1.1.0") + "~ Packages.yaml")
r.step("update SETTINGS", "The installed version changes, my settings don't.", cli("update", "SETTINGS"),
       layers="COMMON 1.0.0 < EXES 1.0.0 < SETTINGS 1.1.0 < LOGS 1.0.0")
r.step("reset the settings, answer stash", "Asking for this file by name does restore it, to the new default.",
       cli("reset", CFG, answer="s"), data=f"~ {CFG}", stash=f"+ {CFG}", has={CFG: "SETTINGS 1.1.0"})
r.step("Delete the settings by hand", "Still counts as clean: a missing ignored file is fine.",
       hand(f"Delete {CFG}", lambda: r.remove(CFG)), cli("verifyAll", says="Clean."), data=f"- {CFG}")
r.notice("A missing ignored file counts as clean, so verifyAll doesn't mention it.", CFG)
r.step("resetAll", "The default comes back, since it was missing.", cli("resetAll"), data=f"+ {CFG}", has={CFG: "SETTINGS 1.1.0"})
r.notice("verifyAll said clean, yet resetAll still adds a file: it brings back the missing default.", CFG)

# ------------------------------------------------------------------------------------------
r.chapter = "5. The life of one file: motd.txt"

BASE = "COMMON 1.0.0 < EXES 1.0.0 < SETTINGS 1.1.0 < LOGS 1.0.0 < MOTD "
motds = {"1.0.0": b"hello", "1.1.0": b"hello again", "1.2.0": None, "1.3.0": b"I am back", "1.4.0": b"changed in 1.4",
         "1.5.0": b"changed in 1.5", "1.6.0": b"changed in 1.6", "1.7.0": None}


def motd_sources():
    for v, c in motds.items():
        r.source("MOTD", v, {RULES: b"be nice\r\n", **({MOTD: c + b"\r\n"} if c else {})})


r.step("Create eight versions of a small package", "1.0 has motd.txt, 1.1 changes it, 1.2 drops it, 1.3 adds it again, 1.4 changes it, 1.5 and 1.6 change and ignore it, 1.7 drops it.",
       hand("Create source/MOTD/1.0.0 to 1.7.0", motd_sources))
r.step("Release all eight", "Eight version folders.", *[a for v in motds for a in release("MOTD", v, MOTD_IGNORE if v in ("1.5.0", "1.6.0") else "")],
       remote="".join(packed("MOTD", v) for v in motds) + "~ Packages.yaml")
r.step("1.0: added", "motd.txt appears.", cli("download", "MOTD", "1.0.0"), data=f"+ {MOTD}; + {RULES}", layers=BASE + "1.0.0")
r.step("1.1: changed", "Replaced without a question, because I didn't touch it.", cli("download", "MOTD", "1.1.0"), data=f"~ {MOTD}", layers=BASE + "1.1.0", has={MOTD: "MOTD 1.1.0"})
r.step("1.2: removed", "motd.txt is deleted.", cli("download", "MOTD", "1.2.0"), data=f"- {MOTD}", layers=BASE + "1.2.0")
r.step("I create my own motd.txt", "Now it's an addition: no installed package has it.",
       hand(f"Create {MOTD}", lambda: r.write(MOTD, b"my own message\r\n")), cli("verifyAll", code=3, says=f"addition   {MOTD}"), data=f"+ {MOTD}")
r.step("1.3: added again, but mine is in the way. Answer cancel", "It asks. After cancel nothing changes, not even the version.",
       cli("download", "MOTD", "1.3.0", answer="c", code=1, says=MOTD))
r.step("1.3 again, answer stash", "Mine goes to the stash, the package's file is installed.",
       cli("download", "MOTD", "1.3.0", answer="s"), data=f"~ {MOTD}", stash=f"+ {MOTD}", layers=BASE + "1.3.0", has={MOTD: "MOTD 1.3.0"})
r.step("I edit it, then 1.4 changes it. Answer delete", "It asks, then my edit is lost and 1.4 is installed.",
       hand(f"Edit {MOTD}", lambda: r.write(MOTD, b"my edit of 1.3\r\n")), cli("download", "MOTD", "1.4.0", answer="d"),
       data=f"~ {MOTD}", layers=BASE + "1.4.0", has={MOTD: "MOTD 1.4.0"})
r.step("1.5: changed and ignored from now on", "Updates leave ignored files alone, so motd.txt keeps the text of 1.4 even though I never edited it.",
       cli("download", "MOTD", "1.5.0"), cli("verifyAll", says="Clean."), layers=BASE + "1.5.0", has={MOTD: "MOTD 1.4.0"})
r.notice("Once a file becomes ignored, updates no longer replace it, even if the player never edited it. They keep the 1.4 text until they reset the file.", MOTD)
r.step("reset motd.txt", "This is how to get the text of 1.5. It asks, because the 1.4 text isn't in any installed version any more.",
       cli("reset", MOTD, answer="d"), data=f"~ {MOTD}", has={MOTD: "MOTD 1.5.0"})
r.notice("It asks about a file the player never edited, because the tool can't tell the old 1.4 text from an edit.", MOTD)
r.step("I edit it, then 1.6 changes it", "No question and no change: the file is mine now.",
       hand(f"Edit {MOTD}", lambda: r.write(MOTD, b"mine forever\r\n")), cli("download", "MOTD", "1.6.0"), data=f"~ {MOTD}", layers=BASE + "1.6.0", has={MOTD: "by hand"})
r.step("1.7: removed, and no longer ignored. Answer stash", "The package drops the file, so mine would be deleted: it asks first.",
       cli("update", "MOTD", answer="s"), data=f"- {MOTD}", stash=f"+ {MOTD}", layers=BASE + "1.7.0")
r.step("Back to 1.0", "Going to an older version works the same way.", cli("download", "MOTD", "1.0.0"), data=f"+ {MOTD}", layers=BASE + "1.0.0", has={MOTD: "MOTD 1.0.0"})
r.step("pop", "MOTD was the top layer: both its files go.", cli("pop"), data=f"- {MOTD}; - {RULES}", layers=BASE[:-len(" < MOTD ")])

# ------------------------------------------------------------------------------------------
r.chapter = "6. Layers: a mod on top"

L1 = "COMMON 1.0.0 < EXES 1.0.0 < SETTINGS 1.1.0 < LOGS 1.0.0"
r.step("download CUSTOM-walls", "It replaces COMMON's wall.dds without a question (that file isn't lost, COMMON has it) and adds neon.dds.",
       cli("download", "CUSTOM-walls"), data=f"~ {WALL}; + {NEON}", layers=L1 + " < CUSTOM-walls 1.0.0", has={WALL: "CUSTOM-walls 1.0.0"})
r.step("verifyAll and verify COMMON", "Clean. The overlap is listed, and for COMMON the texture is 'shadowed', not an error.",
       cli("verifyAll", says=[f"overlap    {WALL}  [COMMON < CUSTOM-walls]", "Clean."]), cli("verify", "COMMON", says=["3 ok, 0 ignored, 1 shadowed", "Clean."]))


def second():
    r.source("COMMON", "1.1.0", {WALL: fake("wall2"), FLOOR: fake("floor"), LEVEL: fake("level", 800), ROOF: fake("roof", 700)})
    r.source("EXES", "1.1.0", {CLIENT: b"MZ\0" + fake("client2", 3100), SERVER: b"MZ\0" + fake("server", 3000)})


r.step("Release COMMON 1.1.0 and EXES 1.1.0", "COMMON changes wall.dds, adds roof.dds and drops startup.tcl. EXES changes the client and now needs COMMON 1.1.0.",
       hand("Create source/COMMON/1.1.0 and source/EXES/1.1.0", second),
       *release("COMMON", "1.1.0", COMMON_RULES), *release("EXES", "1.1.0", exes_rules("1.1.0")),
       remote=packed("COMMON", "1.1.0") + packed("EXES", "1.1.0") + "~ Packages.yaml")
L2 = "COMMON 1.1.0 < EXES 1.1.0 < SETTINGS 1.1.0 < LOGS 1.0.0"
r.step("update EXES", "COMMON moves along because EXES needs it. All layers keep their place, and the mod's wall.dds isn't touched.",
       cli("update", "EXES"), data=f"~ {CLIENT}; + {ROOF}; - {STARTUP}", layers=L2 + " < CUSTOM-walls 1.0.0", has={WALL: "CUSTOM-walls 1.0.0", CLIENT: "EXES 1.1.0"})
r.notice("I updated only EXES, but COMMON moved to 1.1.0 too, because the new EXES needs it. That also deleted startup.tcl and added roof.dds.", STARTUP, ROOF)
r.step("Release COMMON 2.0.0, then update COMMON", "Refused: EXES allows COMMON only up to 1.9.9.",
       hand("Create source/COMMON/2.0.0", lambda: r.source("COMMON", "2.0.0", {WALL: fake("wall3")})), *release("COMMON", "2.0.0"),
       cli("update", "COMMON", code=1, says="COMMON 2.0.0 can't be installed"), remote=packed("COMMON", "2.0.0") + "~ Packages.yaml")
r.step("delete COMMON", "Refused: EXES needs it.", cli("delete", "COMMON", code=1, says="EXES needs COMMON"))
r.step("Edit the mod's texture, then pop. Answer cancel", "It asks about the edited file; neon.dds isn't edited, so it isn't listed.",
       hand(f"Edit {WALL}", lambda: r.write(WALL, fake("mywall4", 2500), "by hand D")), cli("pop", answer="c", code=1, says=WALL), data=f"~ {WALL}")
r.step("pop, answer stash", "The mod goes, and COMMON's NEW wall (1.1.0) appears for the first time.",
       cli("pop", answer="s"), data=f"~ {WALL}; - {NEON}", stash=f"+ {WALL}", layers=L2, has={WALL: "COMMON 1.1.0"})
r.step("delete LOGS", "Its two empty files go. My log and screenshot stay, but nobody ignores them any more, so they are additions now.",
       cli("delete", "LOGS"), cli("verifyAll", code=3, says=["addition   RisingEagle.l00", "addition   data/screenshots/screenshot0.bmp"]),
       data=f"- {LOG}; - {KEEP}", layers="COMMON 1.1.0 < EXES 1.1.0 < SETTINGS 1.1.0")
r.notice("After deleting LOGS, the player's own log and screenshot count as additions, so a later resetAll would offer to stash or delete them.", "RisingEagle.l00", "data/screenshots/screenshot0.bmp")
r.step("download LOGS again", "The empty files are back and mine are ignored again.", cli("download", "LOGS"), cli("verifyAll", says="Clean."),
       data=f"+ {LOG}; + {KEEP}", layers=L2)
r.step("delete SETTINGS, a middle layer, and put it back", "It goes from the middle without a question (unchanged default), then returns on top.",
       cli("delete", "SETTINGS"), cli("download", "SETTINGS"), layers="COMMON 1.1.0 < EXES 1.1.0 < LOGS 1.0.0 < SETTINGS 1.1.0")
L3 = "COMMON 1.1.0 < EXES 1.1.0 < LOGS 1.0.0 < SETTINGS 1.1.0"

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
r.step("publish it again, then download", "Now it is accepted. The mod is installed on top.",
       cli("publish", "CUSTOM-walls", "1.0.0"), cli("download", "CUSTOM-walls"), remote="~ Packages.yaml", data=f"~ {WALL}; + {NEON}", layers=L3 + " < CUSTOM-walls 1.0.0")
L4 = L3 + " < CUSTOM-walls 1.0.0"
if os.name == "nt":
    held = []
    r.step("Reset while the game is running", "Rising2.exe is in use, so the command stops before changing anything (roof.dds stays edited too).",
           hand(f"Edit {CLIENT} and {ROOF}, and keep the EXE open", lambda: (r.write(CLIENT, b"MZ my patch\r\n"), r.write(ROOF, fake("myroof", 700), "by hand E"),
                                                                             held.append(open(TARGET / DATA / CLIENT, "rb")))),
           cli("resetAll", "--dirty=stash", code=1, says="is the game running?"), hand("Close the game", lambda: held.pop().close()),
           data=f"~ {CLIENT}; ~ {ROOF}")
    r.step("The same after closing it", "Both edits go to the stash.", cli("resetAll", "--dirty=stash"), data=f"~ {CLIENT}; ~ {ROOF}",
           stash=f"+ {CLIENT}; + {ROOF}", has={CLIENT: "EXES 1.1.0", ROOF: "COMMON 1.1.0"})
everything = [WALL, FLOOR, ROOF, NEON, LEVEL, CLIENT, SERVER, CFG, LOG, KEEP]
mine = ["RisingEagle.l00", "data/screenshots/screenshot0.bmp"]
r.step("Delete the whole game folder by hand", "Everything is missing. Ignored files (settings, log) aren't reported.",
       hand("Delete Rising2-data", lambda: shutil.rmtree(TARGET / DATA)), cli("verifyAll", code=3, says=f"missing    {CLIENT}"),
       data="; ".join("- " + p for p in everything + mine))
r.step("resetAll", "All package files are back. My log and screenshot are gone, no package has those.", cli("resetAll"), cli("verifyAll", says="Clean."),
       data="; ".join("+ " + p for p in everything))
r.step("Delete .r2pkg by hand", "The tool forgets what is installed: now every file is an addition.",
       hand("Delete .r2pkg", lambda: shutil.rmtree(TARGET / ".r2pkg")), cli("verifyAll", code=3, says=f"addition   {CLIENT}"), layers="")
r.notice("Without .r2pkg the tool doesn't know what is installed, so every game file is reported as an addition.")
r.step("downloadTree EXES again, answer stash", "Files that already match are kept. Only the mod's wall.dds differs from COMMON's, so it asks about that one.",
       cli("downloadTree", "EXES", answer="s", says=WALL), data=f"~ {WALL}", stash=f"+ {WALL}", layers="COMMON 1.1.0 < EXES 1.1.0", has={WALL: "COMMON 1.1.0"})
r.notice("Reinstalling repairs a lost .r2pkg: matching files are kept, and it asks only about the one that differs.", WALL)
r.step("Install the other three again", "Back to normal, without a question.", cli("download", "LOGS"), cli("download", "SETTINGS"), cli("download", "CUSTOM-walls"),
       cli("verifyAll", says="Clean."), data=f"~ {WALL}", layers=L4)

# ------------------------------------------------------------------------------------------
r.chapter = "8. Clear"

r.step("Play a bit, then clear. Answer cancel", "It lists everything that no package has: my settings, log, screenshot and notes. Nothing changes.",
       hand("Edit the settings and write to the log; add a screenshot and notes.txt",
            lambda: (r.write(CFG, b"volume=7 (mine)\r\n"), r.write(LOG, b"game started\r\n"), r.write("data/screenshots/screenshot1.bmp", fake("shot1", 900)), r.write("notes.txt", b"todo\r\n"))),
       cli("clear", answer="c", code=1, says=[CFG, LOG, "screenshot1.bmp", "notes.txt"]),
       data=f"~ {CFG}; ~ {LOG}; + data/screenshots/screenshot1.bmp; + notes.txt")
r.step("clear, answer stash", "Those four files are stashed, the game folder is empty and there are no layers.", cli("clear", answer="s"),
       data="; ".join("- " + p for p in everything + ["data/screenshots/screenshot1.bmp", "notes.txt"]),
       stash=f"+ {CFG}; + {LOG}; + data/screenshots/screenshot1.bmp; + notes.txt", layers="")
r.step("verifyAll and pop with nothing installed", "Clean, and nothing to pop.", cli("verifyAll", says="Clean."), cli("pop", code=1, says="nothing is installed"))
r.step("Start over: downloadTree EXES", "A clean install of the latest versions that fit: COMMON 1.1.0, not 2.0.0.", cli("downloadTree", "EXES"),
       data="; ".join("+ " + p for p in [WALL, FLOOR, ROOF, LEVEL, CLIENT, SERVER]), layers="COMMON 1.1.0 < EXES 1.1.0")
r.step("clear with nothing to lose, answer delete", "It still asks for confirmation, then empties the folder. No new stash.", cli("clear", answer="d"),
       data="; ".join("- " + p for p in [WALL, FLOOR, ROOF, LEVEL, CLIENT, SERVER]), layers="")
gone = [p for p in r.last["target"] if p.startswith("stash/") and r.last["target"][p] is not None]
r.step("clearStash", "All stashes are deleted.", cli("clearStash"), stash="; ".join("- " + p.split("/", 2)[2] for p in gone))
r.notice("It deletes every stash for good, without asking.")

INTRO = """<p>One long run of the real <code>r2pkg</code>. Every step continues from the one before, and shows the folders right after it.
All files are fake.</p><ul>
<li><b>source</b>: folders the packages are made from (shown only when it changes)</li>
<li><b>remote</b>: the package store, here a local folder instead of S3</li>
<li><b>target</b>: the player's side. The game is in <code>Rising2-data</code>; <code>.r2pkg</code> and <code>stash</code> are next to it</li></ul>
<p>After a file name: its first line or size, and in <b>[brackets]</b> where that content comes from, e.g. <code>[COMMON 1.0.0]</code> or <code>[by hand]</code>.
A deleted file is shown once, in the step that deleted it. Each step's expectation was written before the run and is checked file by file:
any other change would mark the step red.</p>"""
sys.exit(r.write_html(HERE / "v1_test1_batch.html", "PackageManager v1, test batch 1", INTRO) > 0)

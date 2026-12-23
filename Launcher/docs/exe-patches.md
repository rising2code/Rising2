# EXE patches

What each option on the **EXE Patch** page (RE_Utils) does, and why. The bytes and offsets are in
[`exepatch.go`](../exepatch.go).

## The idea

The game is from 2008 and we don't have its source code. GameSpy, which ran its login, server list and statistics,
is gone. So the game has to be pointed at a community server, and a few checks that only GameSpy could satisfy have
to be turned off. Each patch replaces a few bytes and keeps the file's length, so nothing else in the exe moves.

The patches at a glance:

| Option | Client | Unofficial server | Official server | In the 2018 community exes |
|---|---|---|---|---|
| Disable auto update | yes | yes | yes | yes |
| Change gamespy.com | yes | yes | yes | yes (`reagspy.com`) |
| Log in over http | yes | yes | yes | yes |
| Don't check GameSpy's signature | yes | yes | yes | yes |
| Compare whole data files | yes | yes | yes | no |
| Report scores with the same IP | - | - | yes | no |
| Report scores with a single player | - | - | yes | no |

The 2018 exes have nothing beyond those four: applying them to the originals, with `reagspy.com` as the domain, gives
the 2018 files byte for byte.

Each patch below ends with **How it was found**: where to look in a disassembler, and what changed. Addresses starting
with `0x8`, `0x9` or `0x4` are what a disassembler shows. For the file offset subtract `0x400000` (true for everything
here except the exe's resources). Addresses are for the client unless noted; the servers have the same code elsewhere.

## Which files are accepted

Only the three originals, recognized by the SHA3-384 of the whole file. The name and extension don't matter, so
`RisingEagle.exe.original` works too.

| File | SHA3-384 |
|---|---|
| `RisingEagle.exe` (client, 2008) | `14715054e196cf014fb53a3a5fed038abd44f5793ca650ecb53399619b1940e0ed73daf9faadf0990635011d22b9c934` |
| `DedicatedServer.exe` (unofficial server, 2008) | `600dbd1fd6b1aa65c2e0c2115dcd3bd2a3fd3e46b03bfcaaa42fc8fc8a8487db3837eb30be14839490b082f2ce8af6a5` |
| `Official_DedicatedServer_131.exe` (official server, 2013) | `74e7340383a9c203cce4857cc703fe89ef21d2724e32d357c3e87e86f06918a8bb40790613b6f7a2c7976d545dc0bdba` |

The offsets are only right for these exact files; in any other build the same place holds different code. An exe that
was already patched is refused too, including the 2018 ones. To change your choice, start again from the original.

## The patches

### Disable auto update

At startup the game asks the developer's server whether a newer version exists. That server is gone, and whoever owns
its domain could answer instead. The game reads the update address from the registry, so changing the domains inside
the exe doesn't cover it.

The patch removes the call that starts the check. The client has a `-noautoupdate` flag for the same purpose, but
then every shortcut needs it.

**How it was found:** by comparing the original with the 2018 exe byte by byte. Besides text, only two small places of
code differed, and this is the first: `E8 35 F8 FF FF` (a call) became five `90` (do nothing) at `0x429BC6`. The
function it called, `0x429400`, opens the registry key `Software\InvasionInteractive\RisingEagle\client\{...}`,
reads `Url`, `Version` and `Tag`, builds the name of a `.cab` file from them and requests it over HTTP. The answer is
stored at `+0x62B0` of the main object, and the main loop (`0x424CF0`) reads it. Following the text
`..\autoupdate\REUpdateTool.exe` leads to the code that starts the updater. Without the call nothing is ever requested.

The official server has the same call but not the `REUpdateTool.exe` text, so there the patch only saves a request.

### Change gamespy.com

The exe contains 12 GameSpy addresses: login, server list, NAT negotiation, statistics, message of the day and so on.
They all end with `gamespy.com`, and only that part is replaced, so `natneg3.gamespy.com` becomes
`natneg3.rising2.net`. Players can then join without editing their hosts file.

- The new domain must be **exactly 11 characters**, because the text sits in a fixed space inside the exe.
- In DNS, one catch-all record (`*.rising2.net`) can send everything to a single server. A web server there can tell
  the services apart by the `Host` header. Most of the traffic isn't web traffic, so a web-only proxy (Cloudflare's
  orange cloud) must be off.
- `http://gamespy.net/...` stays. Those are names inside the XML messages, not addresses, and servers expect them.

**How it was found:** by listing all the text in the exe and searching for `gamespy.com`; the 2018 exes differ in the
same 12 places. The addresses are plain text ending in a zero byte (`67 61 6D 65 73 70 79` is `gamespy`), and some have
a `%s` that the game fills with its own name, `risingeaglepc`. No code changes.

### Log in over http instead of https

The login service is the only address that uses `https`. A community server can't have a certificate for GameSpy's
name, and supporting encryption from 2008 is a problem of its own. The patch changes the address to plain `http`.

The cost: the login request is no longer encrypted on its way to the server.

**How it was found:** in the same comparison. One address differed by 59 bytes instead of 4: without the `s` the rest
of the text moves one place back, and a zero byte fills the end. Search for `.auth.pubsvs.` to find it.

### Don't check GameSpy's signature at login

After login the server sends a certificate that says who the player is, signed with GameSpy's private key. The game
checks the signature, and nobody else has that key. The patch makes the last step of the check, comparing the
signature's hash, always answer "equal".

The cost: the game accepts a certificate from any server it contacts, so the domain has to be one you trust.

**How it was found:** this is the second place of code that the 2018 exes changed, at `0x441C6A`. The function around
it (`0x4419B0`) has the shape of a standard RSA signature check (PKCS#1): it expects the bytes `00 01`, then a run of
`FF`, then `00`, then a fixed header that says MD5 (16 bytes) or SHA-1 (20 bytes). Last, it compares the hash itself
with `repe cmpsb` and returns -5 if it differs. The patch is right after that comparison: `74 05 1B C0 83 D8 FF`, which
turns the result into a number, became `33 C0` (result = 0, "equal") and five `90`. The earlier checks still run, so
the server still has to send a well-formed certificate, such as an old recorded one.

Changing the domain is of little use without this patch and the previous one, so the page ticks both when you tick
the domain.

### Compare whole data files (binary)

When a player joins, the client sends a checksum (CRC) of each of its data files, mostly shaders, and the server
compares them with its own. The game reads those files as *text*, and Windows ends a text file at the first `0x1A`
byte. The shaders are compiled, so 50 of the 72 files in the shader folder contain that byte, and anything after it
can be changed without being noticed.

The game already has a binary mode that it never uses. The patch switches to it in two places:

- the check itself, on the side that matters: sending in the client, comparing in the servers;
- the way that mode opens files. It asks for write access, which fails on read-only files, so it now asks only to read.

**The server and all its players need this patch.** With it on one side only, the checksums differ and joining fails.
The check of `gameserver.tcl` and of the level's files is not changed.

**How it was found:** by starting from the error texts. `SendCrcList -> sending crc data.` leads to the client code
that builds the list, and `Directory structure invalid.` to the server code that compares it. Both call one function
(client `0x83BD90`, unofficial server `0x83BE50`, official `0x83D080`) whose last parameter is 1 or 0. Inside, 1 opens
the file with `"r"` and reads up to the text end, and 0 opens it with `"r+b"` and reads all of it. All 10 calls in each
exe pass 1. The patch changes `6A 01` (push 1) to `6A 00` at the one call that matters:

| Exe | Call changed | `"r+b"` text changed to `"rb"` |
|---|---|---|
| Client (sends) | `0x81553F` | `0x9B1BB4` |
| Unofficial server (compares) | `0x824319` | `0x9E4224` |
| Official server (compares) | `0x825529` | `0x9E528C` |

Every exe contains both the sending and the comparing code, because they were built from the same source, so it's easy
to patch the wrong one. The unofficial server's place was found by searching it for the bytes around the official
one: `6A 01 51 8B 0D ?? ?? ?? ?? 83 C1 64 E8`.

### Report scores when all players have the same IP

*Official server only; the unofficial one has no score reporting.* The server reports scores only if at least two
players have different addresses and each side has a player. It looks like protection against raising your own rank
with a second copy of the game. It also blocks friends behind one router, and testing on one PC.

This patch removes only the address rule. The rules are checked in two places, when a player joins and when a round
starts, so both are patched.

**How it was found:** by going backwards from the text `CreateSession` (the statistics service) to the function that
starts a session, `0x4285B0` in the official server, and then to its two callers. The same function in the unofficial
server doesn't create a session, which is how we know that one never reports.

- **A player joins** (`0x82CBA0`): a loop over the players counts each side and compares every address with the first
  one. Then come three tests in a row, each skipping the start of the session: side one empty (`0x82D01C`), side two
  empty (`0x82D024`), all addresses equal (`0x82D02C`).
- **A round starts** (`0x82ED90`): the same rules, collected into one flag that starts as "not allowed". A different
  address clears it (`0x82F3B4`), an empty side sets it again, and `0x82F3FB` turns it into the yes/no that is passed on.

This patch removes the jumps at `0x82D02C` (`75 12`) and `0x82F3B4` (`74 05`) by writing `90 90`.

### Report scores with a single player

Removes all of those rules, including the address one. Meant for testing the statistics server: on a public server
it lets anyone gain rank alone.

**How it was found:** in the same two functions. When a player joins, all three jumps are removed (`74 22`, `74 1A`
and `75 12` become `90 90`). When a round starts, `0F 94 C0` at `0x82F3FB`, which computes the yes/no, becomes
`B0 01 90`, "always yes".

## What isn't patched

`www.gamespyarcade.com`, `gamespyarcade.com` and `downloads.rising-eagle.com` were seen in network captures of the
game, but none of them is written in the three exes, so there is nothing to replace.

- `downloads.rising-eagle.com` probably comes from the update address in the registry, which "Disable auto update"
  skips. Not confirmed.
- `gamespyarcade.com`: source unknown. It may have been a redirect from GameSpy's original message-of-the-day page.

**How it was checked:** all three exes were searched for these names as plain text and as two-byte text, and the client
also for simple disguises (reversed, XOR, shifted letters). The installed game files and the installer's tables were
searched too; the only hit is a link in the changelog. The client has only three plain HTTP requests (calls to
`0x42D2C0`): the update check, a content list from the same registry address (`REContent/`), and the message of the day.
A network capture that includes the request just *before* one of these names is the best next clue.

If they show up again, the hosts file or the **Hosts / Redirect** page can still redirect them.

## How much was tested

- The four 2018 patches: identical to the exes the community has used since then.
- Same IP: the same bytes as the community's `Official_DedicatedServer_131_local.exe`.
- Data files and single player: worked out from the disassembly, not yet tried in a real match.

## Changing or adding a patch

Add the offset, the original bytes and the new bytes to `exepatch.go`, and the texts to `ui/i18n.js`. Then test on
the real files, which aren't in the repo: put the 2018 exes in a folder, with the originals next to them as
`<name>.original`, set `R2_EXES` to that folder and run `go test`. It checks the original bytes at every offset, and
that the 2018 set still gives the 2018 files.

## Tools and method

No single tool did it. This is what was used, in the order that worked:

1. **A byte-by-byte comparison** of the original and a patched exe (a few lines of Python). With the same file length,
   it gives the exact list of what someone changed. Start here whenever a modified exe exists.
2. **A list of the texts in the exe** (a Python search, or `strings`), as plain and as two-byte text. Error messages,
   addresses and source file names such as `frontline\crc.cc` are still inside and are the best way in.
3. **From a text to the code that uses it:** take the text's address, write it as 4 bytes in reverse order, and search
   the exe for them. `0x9B1BB4` is `B4 1B 9B 00`.
4. **From a function to its callers:** look at every `E8` byte (call); the 4 bytes after it are the distance to the
   target from the next instruction.
5. **A disassembler** for the code around those places: the Python packages `capstone` (instructions) and `pefile` (exe
   sections). Ghidra shows the same with more comfort, and `ghidriff` (compares two exes with Ghidra) was used to
   compare the two servers.
6. **From one exe to another:** search for the bytes around a known place, with `??` for the addresses inside, which
   differ between builds.
7. **Checking:** the Go tests in Docker compare our output with the 2018 files. HxD, or any hex editor, is enough to
   check a place by hand.

Always work on copies, and compare the original bytes at an offset before trusting it, including the ones in this file.

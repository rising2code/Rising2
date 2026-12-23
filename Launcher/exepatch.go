package main

// EXE Patch: byte patches for the game's three original programs. docs/exe-patches.md explains them.
// Every patch keeps the file's length. Offsets are file offsets; add 0x400000 for the address in a disassembler.

import (
	"bytes"
	"crypto/sha3"
	"encoding/hex"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// site is one place in an exe: the original bytes and the patched ones (same length).
type site struct {
	at       int
	from, to string
}

type exeType struct {
	id    string // client, server (unofficial) or official
	hash  string // SHA3-384 of the original file, the only one we patch
	sites map[string][]site
}

const (
	// Start of the update check: call -> 5 NOPs.
	callUpdate, noUpdate = "\xe8\x35\xf8\xff\xff", "\x90\x90\x90\x90\x90"
	// End of the login certificate's signature check: use memcmp's result -> xor eax,eax ("equal").
	checkSign, noSign = "\x74\x05\x1b\xc0\x83\xd8\xff", "\x33\xc0\x90\x90\x90\x90\x90"
	// Data-file CRC: push 1 (text mode) -> push 0 (binary), and open the file with "rb" instead of "r+b".
	crcText, crcBinary  = "\x6a\x01", "\x6a\x00"
	openWrite, openRead = "r+b\x00", "rb\x00\x00"
)

var exeTypes = []exeType{
	{"client", "14715054e196cf014fb53a3a5fed038abd44f5793ca650ecb53399619b1940e0ed73daf9faadf0990635011d22b9c934", map[string][]site{
		"noupdate": {{0x29BC6, callUpdate, noUpdate}},
		"nosign":   {{0x41C6A, checkSign, noSign}},
		"crc":      {{0x41553F, crcText, crcBinary}, {0x5B1BB4, openWrite, openRead}},
	}},
	{"server", "600dbd1fd6b1aa65c2e0c2115dcd3bd2a3fd3e46b03bfcaaa42fc8fc8a8487db3837eb30be14839490b082f2ce8af6a5", map[string][]site{
		"noupdate": {{0x279C6, callUpdate, noUpdate}},
		"nosign":   {{0xAD36A, checkSign, noSign}},
		"crc":      {{0x424319, crcText, crcBinary}, {0x5E4224, openWrite, openRead}},
	}},
	{"official", "74e7340383a9c203cce4857cc703fe89ef21d2724e32d357c3e87e86f06918a8bb40790613b6f7a2c7976d545dc0bdba", map[string][]site{
		"noupdate": {{0x27496, callUpdate, noUpdate}},
		"nosign":   {{0xAEE2A, checkSign, noSign}},
		"crc":      {{0x425529, crcText, crcBinary}, {0x5E528C, openWrite, openRead}},
		// Checked when a player joins (0x42Dxxx) and when a round starts (0x42Fxxx).
		"sameip": {{0x42D02C, "\x75\x12", "\x90\x90"}, {0x42F3B4, "\x74\x05", "\x90\x90"}},
		"oneplayer": {{0x42D01C, "\x74\x22", "\x90\x90"}, {0x42D024, "\x74\x1a", "\x90\x90"},
			{0x42D02C, "\x75\x12", "\x90\x90"}, {0x42F3FB, "\x0f\x94\xc0", "\xb0\x01\x90"}},
	}},
}

// The "domain" and "http" patches replace text, the same in all three programs. The other
// http://gamespy.net/... texts are XML names that are never connected to.
const (
	gameSpyDomain = "gamespy.com"
	authHTTPS     = "https://%s.auth.pubsvs.gamespy.com/AuthService/AuthService.asmx\x00"
	authHTTP      = "http://%s.auth.pubsvs.gamespy.com/AuthService/AuthService.asmx\x00\x00"
)

type ExeInfo struct {
	Path    string   `json:"path"`
	Type    string   `json:"type"`
	Patches []string `json:"patches"` // the ones this program has
}

// InspectExe tells which original program this is. The file's name doesn't matter.
func InspectExe(b []byte) (ExeInfo, error) {
	t, err := findExe(b)
	if err != nil {
		return ExeInfo{}, err
	}
	info := ExeInfo{Type: t.id, Patches: []string{"domain", "http"}}
	for id := range t.sites {
		info.Patches = append(info.Patches, id)
	}
	return info, nil
}

func findExe(b []byte) (exeType, error) {
	sum := sha3.Sum384(b)
	hash := hex.EncodeToString(sum[:])
	for _, t := range exeTypes {
		if t.hash == hash {
			return t, nil
		}
	}
	return exeType{}, M("err.notOriginal")
}

type ExeRequest struct {
	Exe     string   `json:"exe"`
	Out     string   `json:"out"`
	Patches []string `json:"patches"`
	Domain  string   `json:"domain"`
}

// PatchExe returns a patched copy of an original exe.
func PatchExe(b []byte, req ExeRequest) ([]byte, error) {
	t, err := findExe(b)
	if err != nil {
		return nil, err
	}
	out := bytes.Clone(b)
	for _, id := range req.Patches {
		for _, s := range t.sites[id] {
			copy(out[s.at:], s.to)
		}
	}
	if slices.Contains(req.Patches, "http") {
		out = bytes.ReplaceAll(out, []byte(authHTTPS), []byte(authHTTP))
	}
	if slices.Contains(req.Patches, "domain") {
		domain := strings.ToLower(strings.TrimSpace(req.Domain))
		if len(domain) != len(gameSpyDomain) || !domainRe.MatchString(domain) ||
			!strings.Contains(domain, ".") || strings.Contains(domain, "..") {
			return nil, M("err.exeDomain", "domain", domain, "n", len(gameSpyDomain))
		}
		out = bytes.ReplaceAll(out, []byte(gameSpyDomain), []byte(domain))
	}
	return out, nil
}

// ModdedName is the suggested name for the patched copy: X.exe or X.exe.original -> X_modded.exe.
func ModdedName(exe string) string {
	dir, name := filepath.Split(exe)
	if i := strings.LastIndex(strings.ToLower(name), ".exe"); i > 0 {
		name = name[:i]
	}
	return dir + name + "_modded.exe"
}

func SaveExe(req ExeRequest) (Msg, error) {
	src, err := os.ReadFile(req.Exe)
	if err != nil {
		return Msg{}, err
	}
	out, err := PatchExe(src, req)
	if err != nil {
		return Msg{}, err
	}
	// Never write over the file we read, whatever name it is reached by.
	a, _ := os.Stat(req.Exe)
	if b, err := os.Stat(req.Out); err == nil && os.SameFile(a, b) {
		return Msg{}, M("err.sameExe")
	}
	if err := os.WriteFile(req.Out, out, 0o755); err != nil {
		return Msg{}, err
	}
	return M("patch.done", "path", req.Out), nil
}

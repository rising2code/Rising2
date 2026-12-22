// Package r2pkg installs the Rising2 game files as small versioned packages.
// The design is described in PKG_STRUCT.md.
package r2pkg

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"
)

const schemaVersion = 1

// ---------- Version ----------

// Version is always three numbers, e.g. 1.10.0.
type Version [3]int

var versionRE = regexp.MustCompile(`^(0|[1-9]\d{0,5})\.(0|[1-9]\d{0,5})\.(0|[1-9]\d{0,5})$`)

func ParseVersion(s string) (Version, error) {
	m := versionRE.FindStringSubmatch(s)
	if m == nil {
		return Version{}, fmt.Errorf("version %q must be three numbers, like 1.0.0", s)
	}
	var v Version
	for i := range v {
		v[i], _ = strconv.Atoi(m[i+1])
	}
	return v, nil
}

func (v Version) String() string { return fmt.Sprintf("%d.%d.%d", v[0], v[1], v[2]) }

func (v Version) Compare(o Version) int {
	for i := range v {
		if v[i] != o[i] {
			if v[i] < o[i] {
				return -1
			}
			return 1
		}
	}
	return 0
}

func (v *Version) UnmarshalText(b []byte) (err error) {
	*v, err = ParseVersion(string(b))
	return err
}

// ---------- Packages.yaml ----------

type Index struct {
	SchemaVersion int            `yaml:"schemaVersion"`
	Packages      []IndexPackage `yaml:"packages"`
}

type IndexPackage struct {
	Name        string         `yaml:"name"`
	Description string         `yaml:"description"`
	GuiText     string         `yaml:"guiText"`  // from the latest version, so a GUI needs no manifests. "" = no group
	Versions    []IndexVersion `yaml:"versions"` // newest first
}

type IndexVersion struct {
	Version Version `yaml:"version"`
	SHA3    string  `yaml:"sha3"` // of manifest.yaml
}

// Package returns the named package, or nil.
func (x *Index) Package(name string) *IndexPackage {
	for i := range x.Packages {
		if x.Packages[i].Name == name {
			return &x.Packages[i]
		}
	}
	return nil
}

// Latest is the highest version number.
func (p *IndexPackage) Latest() Version { return p.Versions[0].Version }

func (p *IndexPackage) find(v Version) *IndexVersion {
	for i := range p.Versions {
		if p.Versions[i].Version == v {
			return &p.Versions[i]
		}
	}
	return nil
}

// ---------- manifest.yaml ----------

type Manifest struct {
	SchemaVersion int          `yaml:"schemaVersion"`
	Name          string       `yaml:"name"`
	Version       Version      `yaml:"version"`
	Description   string       `yaml:"description"`
	GuiText       string       `yaml:"guiText"` // optional: the group to show it under, e.g. "Extra fun packs"
	DependsOn     []Dependency `yaml:"dependsOn"`
	Zip           ZipInfo      `yaml:"zip"`
	Files         []File       `yaml:"files"`
	Hint          []Rule       `yaml:"hint"`
	Ignore        []Rule       `yaml:"ignore"`
	Remove        []Rule       `yaml:"remove"`
}

type Dependency struct {
	Name       string   `yaml:"name"`
	MinVersion *Version `yaml:"minVersion"` // inclusive, nil = any
	MaxVersion *Version `yaml:"maxVersion"` // inclusive, nil = any
}

func (d Dependency) fits(v Version) bool {
	return (d.MinVersion == nil || v.Compare(*d.MinVersion) >= 0) &&
		(d.MaxVersion == nil || v.Compare(*d.MaxVersion) <= 0)
}

func (d Dependency) String() string {
	s := d.Name
	if d.MinVersion != nil {
		s += " >= " + d.MinVersion.String()
	}
	if d.MaxVersion != nil {
		if d.MinVersion != nil {
			s += " and"
		}
		s += " <= " + d.MaxVersion.String()
	}
	return s
}

type ZipInfo struct {
	SizeBytes int64  `yaml:"sizeBytes"`
	SHA3      string `yaml:"sha3"`
}

type File struct {
	Props FileProps `yaml:"props"`
	Path  string    `yaml:"path"`
}

type FileProps struct {
	Props `yaml:",inline"`
	// OnlyIfNotExist: installing or updating never replaces a file that is already there.
	OnlyIfNotExist bool `yaml:"onlyIfNotExist"`
}

// Props identify the content of a file well enough to notice changes.
type Props struct {
	CRC32     string `yaml:"crc32"` // 8 lowercase hex digits
	SizeBytes int64  `yaml:"sizeBytes"`
}

// Rule is a hint, ignore or remove entry. Path may have wildcards.
type Rule struct {
	Text string `yaml:"text"`
	Path string `yaml:"path"`
	re   *regexp.Regexp
}

// ---------- installed.yaml ----------

type installedFile struct {
	SchemaVersion int              `yaml:"schemaVersion"`
	Layers        []InstalledLayer `yaml:"layers"`
}

// InstalledLayer is one installed package.
type InstalledLayer struct {
	Name    string  `yaml:"name"`
	Version Version `yaml:"version"`
}

// ---------- Reading ----------

func decodeYAML(b []byte, strict bool, out any) error {
	var head struct {
		SchemaVersion int `yaml:"schemaVersion"`
	}
	if err := yaml.Unmarshal(b, &head); err != nil {
		return err
	}
	if head.SchemaVersion > schemaVersion {
		return fmt.Errorf("schemaVersion %d is newer than this program supports (%d): update it", head.SchemaVersion, schemaVersion)
	}
	if head.SchemaVersion < 1 {
		return errors.New("schemaVersion is missing")
	}
	d := yaml.NewDecoder(bytes.NewReader(b))
	d.KnownFields(strict)
	if err := d.Decode(out); err != nil && err != io.EOF {
		return err
	}
	return nil
}

func parseIndex(b []byte) (*Index, error) {
	x := &Index{}
	if err := decodeYAML(b, false, x); err != nil {
		return nil, fmt.Errorf("Packages.yaml: %w", err)
	}
	seen := map[string]bool{}
	for i := range x.Packages {
		p := &x.Packages[i]
		if err := checkName(p.Name); err != nil {
			return nil, fmt.Errorf("Packages.yaml: %w", err)
		}
		if k := strings.ToLower(p.Name); seen[k] {
			return nil, fmt.Errorf("Packages.yaml: %s is listed twice", p.Name)
		} else {
			seen[k] = true
		}
		if len(p.Versions) == 0 {
			return nil, fmt.Errorf("Packages.yaml: %s has no versions", p.Name)
		}
		vers := map[Version]bool{}
		for _, v := range p.Versions {
			if vers[v.Version] {
				return nil, fmt.Errorf("Packages.yaml: %s %s is listed twice", p.Name, v.Version)
			}
			vers[v.Version] = true
			if !sha3RE.MatchString(v.SHA3) {
				return nil, fmt.Errorf("Packages.yaml: %s %s: sha3 must be 96 hex digits (SHA3-384)", p.Name, v.Version)
			}
		}
		p.sortVersions()
	}
	return x, nil
}

var (
	nameRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$`)
	sha3RE = regexp.MustCompile(`^[0-9a-f]{96}$`)
	crcRE  = regexp.MustCompile(`^[0-9a-f]{8}$`)
)

func checkName(s string) error {
	if !nameRE.MatchString(s) || reservedName(s) || strings.EqualFold(s, "null") {
		return fmt.Errorf("package name %q: use only letters, digits, - and _", s)
	}
	return nil
}

// parseManifest reads and checks a manifest. strict also refuses unknown keys, to catch
// typos before publishing; players must still be able to read manifests with extra keys.
func parseManifest(b []byte, name string, ver Version, strict bool) (*Manifest, error) {
	m := &Manifest{}
	fail := func(format string, a ...any) (*Manifest, error) {
		return nil, fmt.Errorf("manifest of %s %s: %w", name, ver, fmt.Errorf(format, a...))
	}
	if err := decodeYAML(b, strict, m); err != nil {
		return fail("%w", err)
	}
	if m.Name != name || m.Version != ver {
		return fail("it describes %s %s", m.Name, m.Version)
	}
	if !sha3RE.MatchString(m.Zip.SHA3) || m.Zip.SizeBytes <= 0 {
		return fail("zip needs sizeBytes and a 96 digit sha3 (SHA3-384)")
	}
	deps := map[string]bool{}
	for _, d := range m.DependsOn {
		if err := checkName(d.Name); err != nil {
			return fail("dependsOn: %w", err)
		}
		if d.Name == name || deps[d.Name] {
			return fail("dependsOn: %s can't be listed here twice, or depend on itself", d.Name)
		}
		if d.MinVersion != nil && d.MaxVersion != nil && d.MinVersion.Compare(*d.MaxVersion) > 0 {
			return fail("dependsOn: %s: minVersion is above maxVersion", d.Name)
		}
		deps[d.Name] = true
	}
	if len(m.Files) == 0 {
		return fail("files is empty")
	}
	seen := map[string]bool{}
	for _, f := range m.Files {
		if err := checkPath(f.Path); err != nil {
			return fail("files: %w", err)
		}
		if !crcRE.MatchString(f.Props.CRC32) || f.Props.SizeBytes < 0 {
			return fail("files: %s needs sizeBytes and an 8 digit crc32", f.Path)
		}
		if seen[key(f.Path)] {
			return fail("files: %s is listed twice (upper and lower case are the same)", f.Path)
		}
		seen[key(f.Path)] = true
	}
	for _, r := range []struct {
		what  string
		rules []Rule
	}{{"hint", m.Hint}, {"ignore", m.Ignore}, {"remove", m.Remove}} {
		for i := range r.rules {
			if err := r.rules[i].compile(r.what == "remove"); err != nil {
				return fail("%s: %w", r.what, err)
			}
		}
	}
	return m, nil
}

// ---------- Writing (by hand, so the files stay nice to read) ----------

func q(s string) string { return strconv.Quote(s) }

func formatIndex(x *Index) []byte {
	var b strings.Builder
	fmt.Fprintf(&b, "schemaVersion: %d\n", schemaVersion)
	if len(x.Packages) == 0 {
		b.WriteString("\npackages: []\n")
		return []byte(b.String())
	}
	b.WriteString("\npackages:\n")
	for i, p := range x.Packages {
		if i > 0 {
			b.WriteString("\n")
		}
		fmt.Fprintf(&b, "  - name: %s\n    description: %s\n", p.Name, q(p.Description))
		if p.GuiText != "" {
			fmt.Fprintf(&b, "    guiText: %s\n", q(p.GuiText))
		}
		b.WriteString("    versions:\n")
		for _, v := range p.Versions {
			fmt.Fprintf(&b, "      - version: %s\n        sha3: %q\n", v.Version, v.SHA3)
		}
	}
	return []byte(b.String())
}

func formatInstalled(layers []InstalledLayer) []byte {
	var b strings.Builder
	fmt.Fprintf(&b, "schemaVersion: %d\n\n# First = bottom layer, last = top layer.\n", schemaVersion)
	if len(layers) == 0 {
		b.WriteString("layers: []\n")
		return []byte(b.String())
	}
	b.WriteString("layers:\n")
	for _, l := range layers {
		fmt.Fprintf(&b, "  - name: %s\n    version: %s\n", l.Name, l.Version)
	}
	return []byte(b.String())
}

const manualPart = `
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
`

// formatNewManifest writes what pack can calculate; the author adds the rest.
func formatNewManifest(m *Manifest) []byte {
	var b strings.Builder
	fmt.Fprintf(&b, "schemaVersion: %d\nname: %s\nversion: %s\ndescription: \"\"\n", schemaVersion, m.Name, m.Version)
	b.WriteString(manualPart)
	fmt.Fprintf(&b, "\nzip:\n  sizeBytes: %d\n  sha3: %q\n", m.Zip.SizeBytes, m.Zip.SHA3)
	b.WriteString("\n# Exact paths, relative to $root.\nfiles:\n")
	for _, f := range m.Files {
		fmt.Fprintf(&b, "  - props: { crc32: %q, sizeBytes: %d }\n    path: %s\n", f.Props.CRC32, f.Props.SizeBytes, q(f.Path))
	}
	return []byte(b.String())
}

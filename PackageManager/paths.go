package r2pkg

import (
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"
)

// key is how paths are compared: Windows ignores case, so we do everywhere.
func key(p string) string { return strings.ToLower(p) }

var reservedRE = regexp.MustCompile(`(?i)^(con|prn|aux|nul|com[0-9]|lpt[0-9])(\..*)?$`)

// reservedName reports names Windows treats as devices.
func reservedName(s string) bool { return reservedRE.MatchString(s) }

// checkPath allows only plain relative paths that work on Windows and Linux and can't
// leave $root.
func checkPath(p string) error { return checkParts(p, `<>:"|?*\`) }

func checkParts(p, forbidden string) error {
	if p == "" || !utf8.ValidString(p) {
		return fmt.Errorf("path %q is empty or not UTF-8", p)
	}
	for _, part := range strings.Split(p, "/") {
		switch {
		case part == "" || part == "." || part == "..":
			return fmt.Errorf("path %q must be relative to $root, without . or ..", p)
		case strings.ContainsAny(part, forbidden) || strings.IndexFunc(part, func(r rune) bool { return r < 32 }) >= 0:
			return fmt.Errorf("path %q has a character that isn't allowed", p)
		case strings.HasSuffix(part, ".") || strings.HasSuffix(part, " ") || reservedName(part):
			return fmt.Errorf("path %q has a name Windows can't store", p)
		}
	}
	return nil
}

// compile checks the rule's path and prepares its wildcards:
// ? = one character, * = anything inside one folder, ** = any folder depth.
func (r *Rule) compile(isRemove bool) error {
	// Wildcards aside, the same limits as real paths ("a*." is fine as a pattern).
	if err := checkParts(strings.NewReplacer("*", "x", "?", "x").Replace(r.Path), `<>:"|\`); err != nil {
		return fmt.Errorf("path %q is not allowed", r.Path)
	}
	parts := strings.Split(r.Path, "/")
	if isRemove && (parts[0] == "*" || parts[0] == "**" || len(parts) > 1 && strings.ContainsAny(parts[0], "*?")) {
		return fmt.Errorf("path %q would remove far too much: start with a real folder or file name", r.Path)
	}
	var b strings.Builder
	b.WriteString("(?is)^")
	for i, part := range parts {
		last := i == len(parts)-1
		if part == "**" {
			if last {
				b.WriteString(".+")
			} else {
				b.WriteString("(?:.+/)?")
			}
			continue
		}
		if strings.Contains(part, "**") {
			return fmt.Errorf("path %q: ** must stand alone between slashes, use * or ? inside a name", r.Path)
		}
		for _, c := range part {
			switch c {
			case '*':
				b.WriteString("[^/]*")
			case '?':
				b.WriteString("[^/]")
			default:
				b.WriteString(regexp.QuoteMeta(string(c)))
			}
		}
		if !last {
			b.WriteString("/")
		}
	}
	b.WriteString("$")
	re, err := regexp.Compile(b.String())
	r.re = re
	return err
}

func matchRule(rules []Rule, p string) *Rule {
	for i := range rules {
		if rules[i].re.MatchString(p) {
			return &rules[i]
		}
	}
	return nil
}

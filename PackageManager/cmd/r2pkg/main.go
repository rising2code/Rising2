// r2pkg is the command line of the Rising2 PackageManager.
package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"slices"
	"strings"

	r2pkg "rising2packagemanager"
	"rising2packagemanager/s3store"
)

// defaultStore is the public bucket, set when building:
// -ldflags "-X main.defaultStore=https://..."
var defaultStore = ""

const usage = `r2pkg: installs the Rising2 game files as packages, into Rising2-data next to this exe.

  downloadManifest                  list all available packages
  downloadPkgManifest PKG [VER]     show one package
  installed                         list installed packages, bottom layer first

  download     PKG [VER]            install one package (repeat to repair it)
  downloadTree PKG [VER]            the same, with what it depends on
  update       PKG                  move to the latest version
  verify       PKG                  check its files
  verifyTree   PKG                  the same, with what it depends on
  verifyAll                         check everything, and find extra files
  reset FILE [PKG] [local|latest]   restore one file, even an ignored one
  resetAll                          restore all changed files, remove extra ones
  top                               show the top package and what pop would do
  pop                               remove the top package
  delete PKG                        remove a package
  clear                             delete everything in Rising2-data
  clearStash                        delete all stashed files

  pack FOLDER PKG VER               zip a folder into the local store
  publish PKG VER [--s3]            make a packed version available (and upload it)

Options:
  --dirty=ask|stash-unknown|stash-all|discard
                      for files that would be lost (default: ask)
                      stash-unknown keeps changed and added files,
                      stash-all also ignored and removable ones
  --ignored           verify, resetAll, top, pop, delete: include all ignored files
  --with-downloaded-ignored
                      the same, but only those that a package has
  --yes               pop, clear, clearStash: don't ask if nothing would be lost
  --verbose           list every file, however many there are

Environment:
  R2PKG_STORE         where packages come from: a URL, or a local folder
  R2PKG_LOCAL_STORE   folder used by pack and publish
  R2PKG_S3_ENDPOINT, _REGION, _BUCKET, _ACCESS_KEY, _SECRET_KEY, [_PREFIX], [_ACL]
                      used by publish --s3
`

var errUsage = errors.New("wrong arguments, run r2pkg without any to see the list")
var errNotClean = errors.New("not clean")

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	err := run(ctx, os.Args[1:])
	stop()
	switch {
	case err == nil:
	case errors.Is(err, errNotClean):
		os.Exit(3)
	default:
		fmt.Fprintln(os.Stderr, "Error:", err)
		if errors.Is(err, errUsage) {
			os.Exit(2)
		}
		os.Exit(1)
	}
}

func run(ctx context.Context, argv []string) error {
	var args []string
	dirty, s3, yes, verbose, scope := r2pkg.Ask, false, false, false, r2pkg.KeepIgnored
	for _, a := range argv {
		switch {
		case a == "--dirty=ask":
		case a == "--dirty=stash-unknown":
			dirty = r2pkg.StashUnknown
		case a == "--dirty=stash-all":
			dirty = r2pkg.StashAll
		case a == "--dirty=discard":
			dirty = r2pkg.Discard
		case a == "--s3":
			s3 = true
		case a == "--yes":
			yes = true
		case a == "--verbose":
			verbose = true
		case a == "--ignored" && scope == r2pkg.KeepIgnored:
			scope = r2pkg.AllIgnored
		case a == "--with-downloaded-ignored" && scope == r2pkg.KeepIgnored:
			scope = r2pkg.DownloadedIgnored
		case a == "--ignored", a == "--with-downloaded-ignored":
			return fmt.Errorf("use only one of --ignored and --with-downloaded-ignored: %w", errUsage)
		case strings.HasPrefix(a, "--"):
			return fmt.Errorf("unknown option %s%s: %w", a, didYouMean(a, options), errUsage)
		default:
			args = append(args, a)
		}
	}
	if len(args) == 0 {
		fmt.Print(usage)
		return nil
	}
	cmd := strings.ToLower(args[0])
	args = args[1:]
	if !slices.ContainsFunc(commands, func(c string) bool { return strings.EqualFold(c, cmd) }) {
		return fmt.Errorf("unknown command %s%s: %w", cmd, didYouMean(cmd, commands), errUsage)
	}
	for _, o := range []struct {
		used bool
		name string
		cmds []string
	}{
		{s3, "--s3", []string{"publish"}},
		{yes, "--yes", []string{"pop", "clear", "clearstash"}},
		{scope != r2pkg.KeepIgnored, ignoredOptions, []string{"verify", "verifytree", "verifyall", "resetall", "top", "pop", "delete"}},
	} {
		if o.used && !slices.Contains(o.cmds, cmd) {
			return fmt.Errorf("%s doesn't work with %s, only with %s: %w", o.name, cmd, strings.Join(o.cmds, ", "), errUsage)
		}
	}
	count := func(lo, hi int) bool { return len(args) >= lo && len(args) <= hi }

	base, err := r2pkg.ExeFolder()
	if err != nil {
		return err
	}
	m := &r2pkg.Manager{Base: base, Warn: func(s string) { fmt.Fprintln(os.Stderr, s) }, Progress: progress()}
	m.Changed = func(r *r2pkg.Result) { showResult(r, verbose) }
	location := os.Getenv("R2PKG_STORE")
	if location == "" {
		location = defaultStore
	}
	if location != "" {
		if m.Store, err = r2pkg.OpenStore(location); err != nil {
			return err
		}
	}
	optVersion := func() (*r2pkg.Version, error) {
		if len(args) < 2 || strings.EqualFold(args[1], "latest") {
			return nil, nil
		}
		v, err := r2pkg.ParseVersion(args[1])
		return &v, err
	}
	// change runs a command that may lose files, and asks first if needed.
	change := func(f func(r2pkg.OnDirty) error) error {
		err := f(dirty)
		var d *r2pkg.DirtyError
		if errors.As(err, &d) {
			if yes && len(d.Files) == 0 {
				return f(r2pkg.Discard)
			}
			choice, e := askUser(cmd, d.Files)
			if e != nil {
				return e
			}
			err = f(choice)
		}
		return err
	}
	showTop := func() error {
		p, r, err := m.Top(scope)
		if err != nil {
			return err
		}
		list, err := m.Installed()
		if err != nil {
			return err
		}
		fmt.Printf("Top layer: %s %s, %s  %s\n", p.Name, p.Version, nFiles(len(p.Files)), p.Description)
		if n := len(list); n > 1 {
			fmt.Printf("Below it:  %s %s\n", list[n-2].Name, list[n-2].Version)
		} else {
			fmt.Println("Below it:  nothing, it is the only layer")
		}
		fmt.Println("pop would do this:")
		showFiles(r, verbose)
		return nil
	}

	switch cmd {
	case "downloadmanifest":
		if !count(0, 0) {
			return errUsage
		}
		x, err := m.DownloadManifest(ctx)
		if err != nil {
			return err
		}
		for _, p := range x.Packages {
			var vers []string
			for _, v := range p.Versions {
				vers = append(vers, v.Version.String())
			}
			group := ""
			if p.GuiText != "" {
				group = "[" + p.GuiText + "] "
			}
			fmt.Printf("%-24s %s%s\n%-24s versions: %s\n", p.Name, group, p.Description, "", strings.Join(vers, ", "))
		}
		return nil
	case "downloadpkgmanifest":
		if !count(1, 2) {
			return errUsage
		}
		v, err := optVersion()
		if err != nil {
			return err
		}
		p, err := m.DownloadPkgManifest(ctx, args[0], v)
		if err != nil {
			return err
		}
		fmt.Printf("%s %s  %s\n%s, download %s\n", p.Name, p.Version, p.Description, nFiles(len(p.Files)), size(p.Zip.SizeBytes))
		for _, d := range p.DependsOn {
			fmt.Println("needs", d)
		}
		for _, f := range p.Files {
			fmt.Printf("  %s  %10s  %s\n", f.Props.CRC32, size(f.Props.SizeBytes), f.Path)
		}
		return nil
	case "installed":
		if !count(0, 0) {
			return errUsage
		}
		list, err := m.Installed()
		for _, l := range list {
			fmt.Println(l.Name, l.Version)
		}
		return err

	case "download", "downloadtree":
		if !count(1, 2) {
			return errUsage
		}
		v, err := optVersion()
		if err != nil {
			return err
		}
		get := m.Download
		if cmd == "downloadtree" {
			get = m.DownloadTree
		}
		return change(func(d r2pkg.OnDirty) error { return get(ctx, args[0], v, d) })
	case "update":
		if !count(1, 1) {
			return errUsage
		}
		return change(func(d r2pkg.OnDirty) error {
			m.Changed = func(r *r2pkg.Result) {
				if len(r.Layers) == 0 {
					fmt.Printf("%s is already at the latest version.\n", args[0])
				}
				showResult(r, verbose)
			}
			return m.Update(ctx, args[0], d)
		})
	case "verify", "verifytree":
		if !count(1, 1) {
			return errUsage
		}
		check := m.Verify
		if cmd == "verifytree" {
			check = m.VerifyTree
		}
		r, err := check(args[0], scope)
		return report(r, err, false)
	case "verifyall":
		if !count(0, 0) {
			return errUsage
		}
		r, err := m.VerifyAll(scope)
		return report(r, err, true)
	case "reset":
		if !count(1, 3) {
			return errUsage
		}
		pkg, latest := "", false
		for i, a := range args[1:] {
			switch {
			case strings.EqualFold(a, "latest"):
				latest = true
			case strings.EqualFold(a, "local"):
			case i == 0:
				pkg = a
			default:
				return errUsage
			}
		}
		if err := showInfo(m, args[0]); err != nil {
			return err
		}
		return change(func(d r2pkg.OnDirty) error { return m.Reset(ctx, args[0], pkg, latest, d) })
	case "top":
		if !count(0, 0) {
			return errUsage
		}
		return showTop()
	case "resetall", "pop", "clear":
		if !count(0, 0) {
			return errUsage
		}
		if cmd == "pop" {
			if err := showTop(); err != nil {
				return err
			}
		}
		return change(func(d r2pkg.OnDirty) error {
			switch cmd {
			case "resetall":
				return m.ResetAll(ctx, d, scope)
			case "pop":
				return m.Pop(ctx, d, scope)
			}
			return m.Clear(d)
		})
	case "delete":
		if !count(1, 1) {
			return errUsage
		}
		return change(func(d r2pkg.OnDirty) error { return m.Delete(ctx, args[0], d, scope) })
	case "clearstash":
		if !count(0, 0) {
			return errUsage
		}
		return clearStash(m, yes)

	case "pack", "publish":
		local := r2pkg.DirStore(os.Getenv("R2PKG_LOCAL_STORE"))
		if local == "" {
			return errors.New("R2PKG_LOCAL_STORE isn't set")
		}
		n := len(args)
		if cmd == "pack" && n != 3 || cmd == "publish" && n != 2 {
			return errUsage
		}
		v, err := r2pkg.ParseVersion(args[n-1])
		if err != nil {
			return err
		}
		if cmd == "pack" {
			file, err := r2pkg.Pack(local, args[0], args[1], v)
			if err != nil {
				return err
			}
			fmt.Printf("Packed files.zip and manifest.yaml. Add dependencies and rules here if needed:\n  %s\n"+
				"Players see it only after: r2pkg publish %s %s\n", file, args[1], v)
			return nil
		}
		var remote r2pkg.WritableStore
		if s3 {
			c, err := s3store.ConfigFromEnv()
			if err != nil {
				return err
			}
			if remote, err = s3store.New(c); err != nil {
				return err
			}
		}
		if err := r2pkg.Publish(ctx, local, remote, args[0], v); err != nil {
			return err
		}
		fmt.Printf("Published: %s %s is now in Packages.yaml. The zip and manifest weren't changed.\n", args[0], v)
		return nil
	}
	return errUsage
}

// report prints what verify found. all = every package was checked, so nothing can be shadowed.
func report(r *r2pkg.Report, err error, all bool) error {
	if err != nil {
		return err
	}
	for _, f := range r.Files {
		if f.State.Clean() {
			continue
		}
		line := fmt.Sprintf("  %-9s  %s", f.State, f.Path)
		if f.Owner != "" {
			line += "  [" + f.Owner + "]"
		}
		if f.Hint != "" {
			line += "  (" + f.Hint + ")"
		}
		fmt.Println(line)
	}
	overlaps := 0
	for _, f := range r.Files {
		switch {
		case f.State == r2pkg.Shadowed: // only when checking single packages
			fmt.Printf("  %-9s  %s  [Warning: the file of %s is used instead]\n", f.State, f.Path, f.Owner)
		case f.State == r2pkg.OK && len(f.ClaimedBy) > 1:
			overlaps++
		}
	}
	downloaded := 0
	for _, f := range r.Files {
		if f.State == r2pkg.Ignored && f.Owner != "" {
			downloaded++
		}
	}
	if n := r.Count(r2pkg.Ignored); n > 0 {
		fmt.Printf("Note: didn't check %s.\n", ignoredNote(n, downloaded))
	}
	line := fmt.Sprintf("%d ok", r.Count(r2pkg.OK))
	if overlaps > 0 { // several packages have the path, and the highest one is in place
		line += fmt.Sprintf(" (%d overlap)", overlaps)
	}
	line += fmt.Sprintf(", %d ignored", r.Count(r2pkg.Ignored))
	if !all {
		line += fmt.Sprintf(", %d shadowed", r.Count(r2pkg.Shadowed))
	}
	fmt.Println(line)
	if n := len(r.Dirty()); n > 0 {
		fmt.Printf("%s need attention.\n", nFiles(n))
		return errNotClean
	}
	fmt.Println("Clean.")
	return nil
}

func askUser(cmd string, files []r2pkg.FileStatus) (r2pkg.OnDirty, error) {
	all, unknown := len(files), 0
	var choices []string
	if all == 0 {
		fmt.Println("No changed or added files would be lost.")
		fmt.Printf("%s: [y]es or [c]ancel? ", cmd)
		choices = []string{"yes"}
	} else {
		fmt.Println("These files would be lost:")
		for _, f := range files {
			fmt.Printf("  %-9s  %10s  %s\n", f.State, size(f.SizeBytes), f.Path)
			if f.State.Unknown() {
				unknown++
			}
		}
		choices = []string{"stash-all", "delete"}
		if unknown > 0 { // otherwise it would be the same as delete
			choices = append(choices, "stash-unknown")
			fmt.Printf("[s]tash-unknown (%d), ", unknown)
		}
		fmt.Printf("stash-[a]ll (%d), [d]elete (%d), or [c]ancel? ", all, all)
	}
	switch answer(append(choices, "cancel")) {
	case "stash-unknown":
		return r2pkg.StashUnknown, nil
	case "stash-all":
		return r2pkg.StashAll, nil
	case "delete", "yes":
		return r2pkg.Discard, nil
	}
	return 0, errCancelled
}

var errCancelled = errors.New("cancelled, nothing was changed")

// answer reads one of the choices, by name or letter, and repeats what was chosen.
// Anything else is "cancel".
func answer(choices []string) string {
	line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
	typed := strings.ToLower(strings.TrimSpace(line))
	fmt.Println()
	for _, c := range choices {
		letter := c[:1]
		if c == "stash-all" {
			letter = "a"
		}
		if typed == c || typed == letter {
			fmt.Printf("You chose '%s'.\n", c)
			return c
		}
	}
	fmt.Printf("%q isn't one of the choices, so nothing happens.\n", typed)
	return "cancel"
}

func clearStash(m *r2pkg.Manager, yes bool) error {
	list, err := m.Stashes()
	if err != nil {
		return err
	}
	files := 0
	for _, s := range list {
		fmt.Printf("  %s  %10s  %10s\n", s.Name, nFiles(s.Files), size(s.SizeBytes))
		files += s.Files
	}
	if len(list) == 0 {
		fmt.Println("The stash is empty.")
		return nil
	}
	if !yes {
		fmt.Printf("[d]elete %s for good, or [c]ancel? ", nFiles(files))
		if answer([]string{"delete", "cancel"}) != "delete" {
			return errCancelled
		}
	}
	if err := m.ClearStash(); err != nil {
		return err
	}
	fmt.Printf("Deleted %s from the stash.\n", nFiles(files))
	return nil
}

// showInfo prints what is known about a file before it is reset, so a typo is easy to see.
func showInfo(m *r2pkg.Manager, file string) error {
	i, err := m.Info(file)
	if err != nil {
		return err
	}
	fmt.Println(i.Path)
	if i.OnDisk == nil {
		fmt.Println("  on disk:  not found")
	} else {
		fmt.Printf("  on disk:  %s, crc32 %s\n            sha3 %s\n", size(i.OnDisk.SizeBytes), i.OnDisk.CRC32, i.SHA3)
	}
	if i.Owner == "" {
		fmt.Println("  package:  none has it")
	} else {
		same := "different"
		if i.OnDisk != nil && *i.OnDisk == i.Want {
			same = "the same"
		}
		fmt.Printf("  package:  %s, crc32 %s, %s  [%s %s]\n", size(i.Want.SizeBytes), i.Want.CRC32, same, i.Owner, i.Version)
	}
	if i.DidYouMean != "" {
		fmt.Println("  did you mean:  " + i.DidYouMean)
	}
	return nil
}

const maxShown = 50 // files per action, unless --verbose

func showFiles(r *r2pkg.Result, verbose bool) {
	shown := map[r2pkg.Action]int{}
	for _, f := range r.Files {
		if shown[f.Action]++; verbose || shown[f.Action] <= maxShown {
			fmt.Printf("  %-7s  %s  [%s -> %s]\n", f.Action, f.Path, f.From, f.To)
		}
	}
	var parts []string
	for _, a := range []r2pkg.Action{r2pkg.Added, r2pkg.Changed, r2pkg.Deleted, r2pkg.Kept} {
		if n := shown[a]; n > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", n, a))
			if n > maxShown && !verbose {
				fmt.Printf("  ... and %d more %s files (--verbose lists all)\n", n-maxShown, a)
			}
		}
	}
	if updated := len(r.Files) - shown[r2pkg.Kept]; updated == 0 {
		parts = append([]string{"0 files updated"}, parts...)
	}
	fmt.Println("  " + strings.Join(parts, ", "))
}

// ignoredNote always names both options, so every message about ignored files reads the same.
func ignoredNote(n, downloaded int) string {
	return fmt.Sprintf("%s that ignore rules cover (%d from a package). Use %s to include them",
		nFiles(n), downloaded, ignoredOptions)
}

const ignoredOptions = "--ignored/--with-downloaded-ignored"

// showResult prints what a command did: packages, files, stash.
func showResult(r *r2pkg.Result, verbose bool) {
	name := func(v *r2pkg.Version) string {
		if v == nil {
			return "(none)"
		}
		return v.String()
	}
	for _, l := range r.Layers {
		fmt.Printf("%s: %s -> %s\n", l.Name, name(l.From), name(l.To))
	}
	showFiles(r, verbose)
	if r.Stashed > 0 {
		fmt.Printf("Stashed %s in %s\n", nFiles(r.Stashed), r.Stash)
	}
	if n := r.IgnoredLeft; n > 0 {
		fmt.Printf("Warning: left alone %s.\n", ignoredNote(n, r.DownloadedIgnoredLeft))
	}
	fmt.Println("Done.")
}

func didYouMean(typed string, all []string) string {
	if c := r2pkg.Closest(typed, all); c != "" {
		return " (did you mean " + c + "?)"
	}
	return ""
}

var (
	commands = []string{"downloadManifest", "downloadPkgManifest", "installed", "download", "downloadTree", "update",
		"verify", "verifyTree", "verifyAll", "reset", "resetAll", "top", "pop", "delete", "clear", "clearStash", "pack", "publish"}
	options = []string{"--dirty=ask", "--dirty=stash-unknown", "--dirty=stash-all", "--dirty=discard", "--ignored",
		"--with-downloaded-ignored", "--yes", "--verbose", "--s3"}
)

func nFiles(n int) string {
	if n == 1 {
		return "1 file"
	}
	return fmt.Sprintf("%d files", n)
}

func size(n int64) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.1f KB", float64(n)/(1<<10))
	}
	return fmt.Sprintf("%d B", n)
}

// progress prints a line per 10%, which also reads well in docker logs.
func progress() func(string, int64, int64) {
	name, last := "", int64(-1)
	return func(pkg string, done, total int64) {
		if pkg != name {
			name, last = pkg, -1
		}
		if step := done * 10 / max(total, 1); step > last {
			last = step
			fmt.Fprintf(os.Stderr, "  %s %d%% of %s\n", pkg, step*10, size(total))
		}
	}
}

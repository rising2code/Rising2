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
  reset FILE [PKG] [local|latest]   restore one file
  resetAll                          restore all changed files, move out extra ones
  pop                               remove the top package
  delete PKG                        remove a package
  clear                             delete everything in Rising2-data
  clearStash                        delete all stashed files

  pack FOLDER PKG VER               zip a folder into the local store
  publish PKG VER [--s3]            make a packed version available (and upload it)

Options:
  --dirty=ask|stash|discard         for files that would be lost (default: ask)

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
	dirty, s3 := r2pkg.Ask, false
	for _, a := range argv {
		switch {
		case a == "--dirty=ask":
		case a == "--dirty=stash":
			dirty = r2pkg.Stash
		case a == "--dirty=discard":
			dirty = r2pkg.Discard
		case a == "--s3":
			s3 = true
		case strings.HasPrefix(a, "--"):
			return fmt.Errorf("unknown option %s: %w", a, errUsage)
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
	if s3 && cmd != "publish" {
		return errUsage
	}
	count := func(lo, hi int) bool { return len(args) >= lo && len(args) <= hi }

	base, err := r2pkg.ExeFolder()
	if err != nil {
		return err
	}
	m := &r2pkg.Manager{Base: base, Warn: func(s string) { fmt.Fprintln(os.Stderr, s) }, Progress: progress()}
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
			choice, e := askUser(d.Files)
			if e != nil {
				return e
			}
			err = f(choice)
		}
		if err == nil {
			fmt.Println("Done.")
		}
		return err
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
			fmt.Printf("%-24s %s\n%-24s versions: %s\n", p.Name, p.Description, "", strings.Join(vers, ", "))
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
		fmt.Printf("%s %s  %s\n%d files, download %s\n", p.Name, p.Version, p.Description, len(p.Files), size(p.Zip.SizeBytes))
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
		return change(func(d r2pkg.OnDirty) error { return m.Update(ctx, args[0], d) })
	case "verify", "verifytree":
		if !count(1, 1) {
			return errUsage
		}
		check := m.Verify
		if cmd == "verifytree" {
			check = m.VerifyTree
		}
		r, err := check(args[0])
		return report(r, err)
	case "verifyall":
		if !count(0, 0) {
			return errUsage
		}
		return report(m.VerifyAll())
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
		return change(func(d r2pkg.OnDirty) error { return m.Reset(ctx, args[0], pkg, latest, d) })
	case "resetall", "pop", "clear":
		if !count(0, 0) {
			return errUsage
		}
		return change(func(d r2pkg.OnDirty) error {
			switch cmd {
			case "resetall":
				return m.ResetAll(ctx, d)
			case "pop":
				return m.Pop(ctx, d)
			}
			return m.Clear(d)
		})
	case "delete":
		if !count(1, 1) {
			return errUsage
		}
		return change(func(d r2pkg.OnDirty) error { return m.Delete(ctx, args[0], d) })
	case "clearstash":
		if !count(0, 0) {
			return errUsage
		}
		return m.ClearStash()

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
			fmt.Printf("Packed. Add dependencies and rules here if needed:\n  %s\nThen run: r2pkg publish %s %s\n", file, args[1], v)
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
		fmt.Println("Published.")
		return nil
	}
	return errUsage
}

func report(r *r2pkg.Report, err error) error {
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
	for _, f := range r.Files {
		if len(f.ClaimedBy) > 1 {
			fmt.Printf("  overlap    %s  [%s]\n", f.Path, strings.Join(f.ClaimedBy, " < "))
		}
	}
	fmt.Printf("%d ok, %d ignored, %d shadowed\n", r.Count(r2pkg.OK), r.Count(r2pkg.Ignored), r.Count(r2pkg.Shadowed))
	if n := len(r.Dirty()); n > 0 {
		fmt.Printf("%d files need attention.\n", n)
		return errNotClean
	}
	fmt.Println("Clean.")
	return nil
}

func askUser(files []r2pkg.FileStatus) (r2pkg.OnDirty, error) {
	if len(files) == 0 {
		fmt.Println("This deletes everything in Rising2-data. No changed or added files would be lost.")
		fmt.Print("[d]elete or [c]ancel? ")
	} else {
		fmt.Println("These files would be lost:")
		for _, f := range files {
			fmt.Printf("  %-9s  %10s  %s\n", f.State, size(f.SizeBytes), f.Path)
		}
		fmt.Print("[s]tash them first, [d]elete them, or [c]ancel? ")
	}
	line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
	switch a := strings.ToLower(strings.TrimSpace(line)); {
	case slices.Contains([]string{"s", "stash"}, a) && len(files) > 0:
		return r2pkg.Stash, nil
	case slices.Contains([]string{"d", "delete"}, a):
		return r2pkg.Discard, nil
	}
	return 0, errors.New("cancelled, nothing was changed")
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

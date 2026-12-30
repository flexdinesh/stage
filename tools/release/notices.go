package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// noticesFile is the committed output, embedded in every binary
// (server/internal/notices) and packaged beside LICENSE under its base name.
const noticesFile = "server/internal/notices/THIRD_PARTY_NOTICES.txt"

// noticesName is the file every package holds beside LICENSE.
const noticesName = "THIRD_PARTY_NOTICES.txt"

// allowedLicenses are the SPDX ids Stage may ship. Anything else stops the
// generator: read the terms, then extend the list or drop the dependency.
var allowedLicenses = []string{
	"0BSD", "Apache-2.0", "BSD-2-Clause", "BSD-3-Clause", "CC0-1.0", "ISC", "MIT", "MIT-0", "OFL-1.1",
	"LicenseRef-Public-Domain", // SQLite
}

const (
	sectionGo    = "Go"
	sectionJS    = "JavaScript and CSS"
	sectionFonts = "Fonts"
	sectionIcons = "Icons"
)

var noticeSections = []string{sectionGo, sectionJS, sectionFonts, sectionIcons}

type licenseText struct{ file, body string }

// component is one bundled third party.
type component struct {
	section, name, version string
	licenses               []string // sorted SPDX ids, all of which apply
	note                   string
	texts                  []licenseText
}

func (c component) id() string { return strings.TrimSpace(c.name + " " + c.version) }

func cmdNotices(args []string, w io.Writer) error {
	fs := flag.NewFlagSet("notices", flag.ContinueOnError)
	root := fs.String("root", "../..", "repository root, with the product packages installed (pnpm install)")
	check := fs.Bool("check", false, "fail when the committed file differs instead of writing it")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return errors.New("usage: release notices [-root DIR] [-check]")
	}
	dir, err := filepath.Abs(*root)
	if err != nil {
		return err
	}
	comps, err := collectNotices(dir)
	if err != nil {
		return err
	}
	out := renderNotices(comps)
	path := filepath.Join(dir, filepath.FromSlash(noticesFile))
	if *check {
		old, err := os.ReadFile(path)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		if !bytes.Equal(old, out) {
			return fmt.Errorf("%s is out of date: run `mise run notices` and commit it", noticesFile)
		}
	} else if err := os.WriteFile(path, out, 0o644); err != nil {
		return err
	}
	counts := map[string]int{}
	for _, c := range comps {
		counts[c.section]++
	}
	for _, s := range noticeSections {
		fmt.Fprintf(w, "%-20s %d\n", s, counts[s])
	}
	return nil
}

func collectNotices(root string) ([]component, error) {
	goComps, err := goComponents(root)
	if err != nil {
		return nil, err
	}
	jsComps, err := jsComponents(root)
	if err != nil {
		return nil, err
	}
	assets, err := assetComponents(root)
	if err != nil {
		return nil, err
	}
	comps := slices.Concat(goComps, jsComps, assets)
	slices.SortFunc(comps, func(a, b component) int {
		if d := slices.Index(noticeSections, a.section) - slices.Index(noticeSections, b.section); d != 0 {
			return d
		}
		return strings.Compare(a.name+"\x00"+a.version, b.name+"\x00"+b.version)
	})
	return comps, nil
}

// assetComponents are third-party files and drawings kept in this repository.
func assetComponents(root string) ([]component, error) {
	const font = "server/internal/appicon/font/OFL.txt"
	ofl, err := readLicense(filepath.Join(root, filepath.FromSlash(font)))
	if err != nil {
		return nil, err
	}
	geist, err := newComponent(sectionFonts, "Geist Black", "(subset for app icon badges)", []licenseText{{font, ofl}})
	if err != nil {
		return nil, err
	}
	return []component{geist, {
		section: sectionIcons, name: "simple-icons", version: "(macOS and Ubuntu logo paths)", licenses: []string{"CC0-1.0"},
		texts: []licenseText{{"packages/app/src/components/icons.tsx", "Dedicated to the public domain under CC0 1.0 Universal:\nhttps://creativecommons.org/publicdomain/zero/1.0/legalcode\n\nLogos are trademarks of their owners."}},
	}}, nil
}

// newComponent identifies the licenses of texts and refuses any that is not
// allowed, or a component none of whose texts is a known license.
func newComponent(section, name, version string, texts []licenseText) (component, error) {
	c := component{section: section, name: name, version: version, texts: texts}
	if len(texts) == 0 {
		return c, fmt.Errorf("%s has no license text", c.id())
	}
	for _, t := range texts {
		ids := identifyLicenses(t.body)
		if len(ids) == 0 && licenseNameRe.MatchString(filepath.Base(t.file)) {
			return c, fmt.Errorf("%s: %s is not a license this tool knows (identifyLicenses)", c.id(), t.file)
		}
		c.licenses = append(c.licenses, ids...)
	}
	slices.Sort(c.licenses)
	c.licenses = slices.Compact(c.licenses)
	if len(c.licenses) == 0 {
		return c, fmt.Errorf("%s has no license text", c.id())
	}
	for _, id := range c.licenses {
		if !slices.Contains(allowedLicenses, id) {
			return c, fmt.Errorf("%s is licensed %s, which is not in allowedLicenses", c.id(), id)
		}
	}
	return c, nil
}

// licensePhrases identify a license by words of its own text.
var licensePhrases = []struct{ id, phrase string }{
	{"Apache-2.0", "apache license version 2.0, january 2004"},
	{"ISC", "permission to use, copy, modify, and/or distribute this software for any purpose with or without fee is hereby granted, provided that"},
	{"ISC", "permission to use, copy, modify, and distribute this software for any purpose with or without fee is hereby granted, provided that"},
	{"0BSD", "permission to use, copy, modify, and/or distribute this software for any purpose with or without fee is hereby granted."},
	{"OFL-1.1", "sil open font license version 1.1"},
	{"CC0-1.0", "cc0 1.0 universal"},
	{"LicenseRef-Public-Domain", "has been dedicated to the public domain"},
	// Not allowed; named so that the error says what was found.
	{"MPL", "mozilla public license"},
	{"GPL", "gnu general public license"},
	{"LGPL", "gnu lesser general public license"},
	{"AGPL", "gnu affero general public license"},
	{"EPL", "eclipse public license"},
	{"CDDL", "common development and distribution license"},
	{"BUSL-1.1", "business source license"},
	{"SSPL-1.0", "server side public license"},
	{"Elastic-2.0", "elastic license"},
	{"Commons-Clause", "commons clause"},
	{"CC-BY-NC/SA/ND", "creative commons attribution-"},
	{"BSD-4-Clause", "all advertising materials mentioning"},
}

func identifyLicenses(text string) []string {
	s := strings.ToLower(strings.Join(strings.Fields(text), " "))
	var ids []string
	for _, l := range licensePhrases {
		if strings.Contains(s, l.phrase) {
			ids = append(ids, l.id)
		}
	}
	if strings.Contains(s, "permission is hereby granted, free of charge, to any person obtaining a copy of this software") {
		if strings.Contains(s, "permission notice shall be included in") {
			ids = append(ids, "MIT")
		} else {
			ids = append(ids, "MIT-0")
		}
	}
	if strings.Contains(s, "redistributions of source code must retain the above copyright") {
		if strings.Contains(s, "neither the name") {
			ids = append(ids, "BSD-3-Clause")
		} else {
			ids = append(ids, "BSD-2-Clause")
		}
	}
	slices.Sort(ids)
	return slices.Compact(ids)
}

var (
	licenseNameRe = regexp.MustCompile(`(?i)^(un)?(licen[sc]e|copying)`)
	noticeNameRe  = regexp.MustCompile(`(?i)^((un)?licen[sc]e|copying|notice|copyright|third.?party)`)
)

// licenseFiles are the names of dir's license and notice files, sorted.
func licenseFiles(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, e := range entries {
		if e.Type().IsRegular() && noticeNameRe.MatchString(e.Name()) && !slices.Contains([]string{".go", ".js", ".ts"}, filepath.Ext(e.Name())) {
			names = append(names, e.Name())
		}
	}
	return names, nil
}

// readLicense reads a text with line endings and trailing space normalized,
// so that equal texts are equal.
func readLicense(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	lines := strings.Split(strings.ReplaceAll(strings.TrimPrefix(string(data), "\ufeff"), "\r\n", "\n"), "\n")
	for i, l := range lines {
		lines[i] = strings.TrimRight(l, " \t\f\r")
	}
	return strings.Trim(strings.Join(lines, "\n"), "\n"), nil
}

// goBuilds are the Go programs Stage ships, with the release and Docker
// builds' tags. MyGo's own tags only leave code out (scripts/release.sh).
var goBuilds = []struct {
	dir, tags string
	packages  []string
	targets   []string
}{
	{"server", "", []string{"./cmd/stage", "./cmd/stage-worker"}, cliTargets},
	{"server", "postgres", []string{"./cmd/stage"}, []string{"linux-amd64", "linux-arm64"}},
	{"desktop/app", "", []string{"."}, []string{"linux-amd64", "linux-arm64", "darwin-arm64", "darwin-amd64"}},
}

type goPackage struct {
	Dir    string
	Module *struct {
		Path, Version, Dir string
		Main               bool
	}
}

// goComponents are the modules linked into any shipped Go program on any
// release target, and the standard library.
func goComponents(root string) ([]component, error) {
	type module struct {
		path, version, dir string
		dirs               map[string]bool // of its linked packages, relative
	}
	mods := map[string]*module{}
	for _, b := range goBuilds {
		for _, t := range b.targets {
			goos, arch, _ := strings.Cut(t, "-")
			out, err := goTool(filepath.Join(root, filepath.FromSlash(b.dir)), []string{"GOOS=" + goos, "GOARCH=" + arch, "CGO_ENABLED=0"},
				slices.Concat([]string{"list", "-deps", "-json=Dir,Module", "-tags=" + b.tags}, b.packages)...)
			if err != nil {
				return nil, err
			}
			for dec := json.NewDecoder(bytes.NewReader(out)); ; {
				var p goPackage
				if err := dec.Decode(&p); errors.Is(err, io.EOF) {
					break
				} else if err != nil {
					return nil, err
				}
				if p.Module == nil || p.Module.Main {
					continue
				}
				key := p.Module.Path + "@" + p.Module.Version
				m := mods[key]
				if m == nil {
					m = &module{p.Module.Path, p.Module.Version, p.Module.Dir, map[string]bool{}}
					mods[key] = m
				}
				rel, err := filepath.Rel(m.dir, p.Dir)
				if err != nil {
					return nil, err
				}
				// A license may also sit beside the packages it covers.
				for ; ; rel = filepath.Dir(rel) {
					m.dirs[rel] = true
					if rel == "." {
						break
					}
				}
			}
		}
	}
	linked := map[string]bool{}
	for _, m := range mods {
		linked[m.path] = true
	}
	var comps []component
	for _, m := range mods {
		var texts []licenseText
		for rel := range m.dirs {
			names, err := licenseFiles(filepath.Join(m.dir, rel))
			if err != nil {
				return nil, err
			}
			for _, name := range names {
				file := filepath.ToSlash(filepath.Join(rel, name))
				body, err := readLicense(filepath.Join(m.dir, rel, name))
				if err != nil {
					return nil, err
				}
				switch m.path + "/" + file {
				case "modernc.org/memory/LICENSE-LOGO": // the project logo, not in the module's code
					continue
				case "modernc.org/sqlite/LICENSE-3RD-PARTY.md":
					// Repeats its dependencies, linked or not (an MPL-2.0 one
					// is not), so only check that the linked ones are here.
					if err := sqliteCovered(body, linked); err != nil {
						return nil, err
					}
					continue
				}
				texts = append(texts, licenseText{file, body})
			}
		}
		slices.SortFunc(texts, func(a, b licenseText) int { return strings.Compare(a.file, b.file) })
		c, err := newComponent(sectionGo, m.path, m.version, texts)
		if err != nil {
			return nil, err
		}
		comps = append(comps, c)
	}
	std, err := goStandardLibrary(root)
	return append(comps, std), err
}

var sqliteRowRe = regexp.MustCompile(`(?m)^\| \[([^\]]+)\]`)

// sqliteCovered checks the "linked into your program" table of
// modernc.org/sqlite's LICENSE-3RD-PARTY.md: each row is a module of ours or
// has its text in a file this tool includes.
func sqliteCovered(text string, linked map[string]bool) error {
	_, s, ok := strings.Cut(text, "\n## 1. Components linked into your program\n")
	s, _, ok2 := strings.Cut(s, "\n## 2. ")
	rows := sqliteRowRe.FindAllStringSubmatch(s, -1)
	if !ok || !ok2 || len(rows) == 0 {
		return errors.New("modernc.org/sqlite/LICENSE-3RD-PARTY.md has a new layout: update sqliteCovered")
	}
	covered := []string{
		"Go", "go-netdb", "musl libc", "NixOS/nixpkgs", // modernc.org/libc/LICENSE-3RD-PARTY.md
		"SQLite", "SQLite `test_demovfs.c`", "sqlite-vec", // LICENSE-SQLITE, LICENSE-SQLITE_VEC
	}
	for _, r := range rows {
		if !linked[r[1]] && !slices.Contains(covered, r[1]) {
			return fmt.Errorf("modernc.org/sqlite links %s, whose license is not included: update sqliteCovered", r[1])
		}
	}
	return nil
}

func goStandardLibrary(root string) (component, error) {
	out, err := goTool(filepath.Join(root, "server"), nil, "env", "GOROOT", "GOVERSION")
	if err != nil {
		return component{}, err
	}
	goroot, version, _ := strings.Cut(strings.TrimSpace(string(out)), "\n")
	body, err := readLicense(filepath.Join(goroot, "LICENSE"))
	if err != nil {
		return component{}, err
	}
	return newComponent(sectionGo, "Go standard library", strings.TrimPrefix(version, "go"), []licenseText{{"LICENSE", body}})
}

func goTool(dir string, env []string, args ...string) ([]byte, error) {
	cmd := exec.Command("go", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), env...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("go %s in %s: %w\n%s", strings.Join(args, " "), dir, err, stderr.Bytes())
	}
	return out, nil
}

// jsRoots are the packages Vite bundles. Their dependencies are bundled or
// may be; their devDependencies are build tools, except jsEmitted.
var jsRoots = []string{"apps/web", "desktop/app/ui"}

// jsEmitted are the build tools that write code of their own into a bundle
// (module preload, chunk helpers), as a path of package names from a root.
// Their LICENSE.md also lists what is bundled into the tool itself, which
// starts at cut and is not shipped.
var jsEmitted = []struct {
	path []string
	cut  string
}{
	{[]string{"vite"}, "\n# Licenses of bundled dependencies\n"},
	{[]string{"vite", "rolldown"}, ""},
}

type packageJSON struct {
	Name                 string            `json:"name"`
	Version              string            `json:"version"`
	License              string            `json:"license"`
	Dependencies         map[string]string `json:"dependencies"`
	OptionalDependencies map[string]string `json:"optionalDependencies"`
	PeerDependencies     map[string]string `json:"peerDependencies"`
	OS                   []string          `json:"os"`
	CPU                  []string          `json:"cpu"`
}

func readPackageJSON(dir string) (packageJSON, error) {
	var p packageJSON
	data, err := os.ReadFile(filepath.Join(dir, "package.json"))
	if err != nil {
		return p, err
	}
	if err := json.Unmarshal(data, &p); err != nil {
		return p, fmt.Errorf("%s/package.json: %w", dir, err)
	}
	return p, nil
}

// resolvePackage finds a dependency of the package at dir as pnpm links it:
// in its own node_modules or beside it. Hoisted packages do not count.
func resolvePackage(dir, pkg, name string) (string, bool) {
	dirs := []string{filepath.Join(dir, "node_modules")}
	if parent, ok := strings.CutSuffix(filepath.ToSlash(dir), "/node_modules/"+pkg); ok {
		dirs = append(dirs, filepath.Join(filepath.FromSlash(parent), "node_modules"))
	}
	for _, d := range dirs {
		if p, err := filepath.EvalSymlinks(filepath.Join(d, filepath.FromSlash(name))); err == nil {
			return p, true
		}
	}
	return "", false
}

func jsComponents(root string) ([]component, error) {
	var comps []component
	seen := map[string]bool{}
	add := func(dir, cut string) error {
		p, err := readPackageJSON(dir)
		if err != nil {
			return err
		}
		id := p.Name + "@" + p.Version
		if seen[id] {
			return nil
		}
		seen[id] = true
		c, err := jsComponent(dir, p, cut)
		comps = append(comps, c)
		return err
	}
	visited := map[string]bool{}
	var walk func(dir string, own bool) error
	walk = func(dir string, own bool) error {
		if visited[dir] {
			return nil
		}
		visited[dir] = true
		if !own {
			if err := add(dir, ""); err != nil {
				return err
			}
		}
		p, err := readPackageJSON(dir)
		if err != nil {
			return err
		}
		for _, deps := range []map[string]string{p.Dependencies, p.OptionalDependencies, p.PeerDependencies} {
			for name, spec := range deps {
				if strings.HasPrefix(name, "@types/") { // declarations only, no code
					continue
				}
				dep, ok := resolvePackage(dir, p.Name, name)
				if !ok {
					if _, required := p.Dependencies[name]; required {
						return fmt.Errorf("%s of %s is not installed: run `mise run notices`", name, p.Name)
					}
					continue
				}
				// A platform binary cannot be in a browser bundle.
				if q, err := readPackageJSON(dep); err != nil {
					return err
				} else if len(q.OS)+len(q.CPU) > 0 {
					continue
				}
				if err := walk(dep, strings.HasPrefix(spec, "workspace:")); err != nil {
					return err
				}
			}
		}
		return nil
	}
	for _, r := range jsRoots {
		dir, err := filepath.EvalSymlinks(filepath.Join(root, filepath.FromSlash(r)))
		if err != nil {
			return nil, err
		}
		if err := walk(dir, true); err != nil {
			return nil, err
		}
		for _, e := range jsEmitted {
			at, pkg := dir, ""
			for _, name := range e.path {
				next, ok := resolvePackage(at, pkg, name)
				if !ok {
					return nil, fmt.Errorf("%s of %s is not installed: run `mise run notices`", strings.Join(e.path, " > "), r)
				}
				at, pkg = next, name
			}
			if err := add(at, e.cut); err != nil {
				return nil, err
			}
		}
	}
	return comps, nil
}

func jsComponent(dir string, p packageJSON, cut string) (component, error) {
	id := p.Name + " " + p.Version
	chosen, err := chooseLicense(p.License)
	if err != nil {
		return component{}, fmt.Errorf("%s: %w", id, err)
	}
	names, err := licenseFiles(dir)
	if err != nil {
		return component{}, err
	}
	var texts []licenseText
	for _, name := range names {
		body, err := readLicense(filepath.Join(dir, name))
		if err != nil {
			return component{}, err
		}
		if cut != "" {
			head, _, ok := strings.Cut(body, cut)
			if !ok {
				return component{}, fmt.Errorf("%s: %s has no %q: update jsEmitted", id, name, strings.TrimSpace(cut))
			}
			body = strings.TrimRight(head, "\n")
		}
		// Of a dual license only the chosen side's text applies.
		if ids := identifyLicenses(body); strings.Contains(p.License, " OR ") && len(ids) > 0 && !slices.ContainsFunc(ids, func(id string) bool { return slices.Contains(chosen, id) }) {
			continue
		}
		texts = append(texts, licenseText{name, body})
	}
	c, err := newComponent(sectionJS, p.Name, p.Version, texts)
	if err != nil {
		return c, err
	}
	for _, l := range chosen {
		if !slices.Contains(c.licenses, l) {
			return c, fmt.Errorf("%s declares %s but ships no such text (found %s)", id, l, strings.Join(c.licenses, ", "))
		}
	}
	if strings.Contains(p.License, " OR ") {
		c.note = "offered under " + strings.Trim(p.License, "()") + "; used under " + strings.Join(chosen, " AND ")
	}
	if slices.Contains(chosen, "OFL-1.1") {
		c.section = sectionFonts
	}
	return c, nil
}

// chooseLicense picks the first alternative of a flat SPDX expression whose
// licenses are all allowed.
func chooseLicense(expr string) ([]string, error) {
	flat := expr
	if strings.HasPrefix(flat, "(") && strings.HasSuffix(flat, ")") {
		flat = flat[1 : len(flat)-1]
	}
	if flat == "" || strings.ContainsAny(flat, "()") {
		return nil, fmt.Errorf("unsupported license expression %q", expr)
	}
	for alt := range strings.SplitSeq(flat, " OR ") {
		ids := strings.Split(alt, " AND ")
		if !slices.ContainsFunc(ids, func(id string) bool { return !slices.Contains(allowedLicenses, id) }) {
			return ids, nil
		}
	}
	return nil, fmt.Errorf("licensed %s, which is not in allowedLicenses", expr)
}

// renderNotices writes the list of components, then every distinct text once
// under the names of all components it belongs to.
func renderNotices(comps []component) []byte {
	var b bytes.Buffer
	b.WriteString(`THIRD-PARTY NOTICES

Stage is MIT licensed (LICENSE). Its CLI, server, worker, desktop app and
Docker image bundle the components below. One list covers every build, so a
given build may hold fewer. Each license text follows the list once, under
every component it applies to.

Generated by "mise run notices". Do not edit.
`)
	nameW, versionW := 0, 0
	for _, c := range comps {
		nameW, versionW = max(nameW, len(c.name)), max(versionW, len(c.version))
	}
	section := ""
	for _, c := range comps {
		if c.section != section {
			section = c.section
			fmt.Fprintf(&b, "\n%s\n\n", section)
		}
		fmt.Fprintf(&b, "  %-*s  %-*s  %s\n", nameW, c.name, versionW, c.version, strings.Join(c.licenses, " AND "))
		if c.note != "" {
			fmt.Fprintf(&b, "  %-*s  %s\n", nameW, "", c.note)
		}
	}
	var order []string
	owners := map[string][]string{}
	for _, c := range comps {
		for _, t := range c.texts {
			if owners[t.body] == nil {
				order = append(order, t.body)
			}
			owners[t.body] = append(owners[t.body], c.id()+": "+t.file)
		}
	}
	rule := strings.Repeat("=", 80)
	for _, body := range order {
		fmt.Fprintf(&b, "\n%s\n%s\n%s\n\n%s\n", rule, strings.Join(owners[body], "\n"), rule, body)
	}
	return b.Bytes()
}

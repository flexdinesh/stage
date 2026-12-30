package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const (
	mitText = "MIT License\n\nCopyright (c) 2020 A\n\nPermission is hereby granted, free of charge, to any person obtaining a copy\nof this software. The above copyright notice and this permission notice shall be included in all copies."
	mplText = "Mozilla Public License Version 2.0"
	apache  = "Apache License\n   Version 2.0, January 2004"
)

func TestChooseLicense(t *testing.T) {
	for expr, want := range map[string][]string{
		"MIT":                        {"MIT"},
		"(MPL-2.0 OR Apache-2.0)":    {"Apache-2.0"},
		"MIT AND ISC":                {"MIT", "ISC"},
		"GPL-3.0-only":               nil,
		"MIT AND GPL-3.0-only":       nil,
		"":                           nil,
		"(MIT OR GPL-2.0) AND OTHER": nil,
	} {
		got, err := chooseLicense(expr)
		if !slices.Equal(got, want) || (err != nil) != (want == nil) {
			t.Errorf("chooseLicense(%q) = %v, %v; want %v", expr, got, err, want)
		}
	}
}

func TestNewComponentRefuses(t *testing.T) {
	for name, texts := range map[string][]licenseText{
		"no text":              nil,
		"unknown license":      {{"LICENSE", "All rights reserved."}},
		"license not allowed":  {{"LICENSE", mplText}},
		"one text not allowed": {{"LICENSE", mitText}, {"sub/LICENSE", mplText}},
		"only a notice":        {{"NOTICE", "Copyright A"}},
	} {
		if c, err := newComponent(sectionGo, "m", "v1", texts); err == nil {
			t.Errorf("%s: accepted %v", name, c.licenses)
		}
	}
}

// writePackage adds an npm package at dir.
func writePackage(t *testing.T, dir, manifest string, files map[string]string) {
	t.Helper()
	write(t, filepath.Join(dir, "package.json"), []byte(manifest))
	for name, body := range files {
		write(t, filepath.Join(dir, name), []byte(body))
	}
}

// jsFixture is a repository whose two bundle roots use lib, which needs dep.
func jsFixture(t *testing.T) string {
	root := t.TempDir()
	for _, r := range jsRoots {
		dir := filepath.Join(root, filepath.FromSlash(r))
		writePackage(t, dir, `{"name":"@x/root","dependencies":{"@x/shared":"workspace:*"},"devDependencies":{"vite":"1","linter":"1"}}`, nil)
		nm := filepath.Join(dir, "node_modules")
		writePackage(t, filepath.Join(nm, "vite"), `{"name":"vite","version":"1.0.0","license":"MIT"}`, map[string]string{"LICENSE.md": mitText + "\n\n# Licenses of bundled dependencies\n" + mplText})
		writePackage(t, filepath.Join(nm, "rolldown"), `{"name":"rolldown","version":"1.0.0","license":"MIT"}`, map[string]string{"LICENSE": mitText})
		writePackage(t, filepath.Join(nm, "linter"), `{"name":"linter","version":"1.0.0","license":"GPL-3.0-only"}`, nil)
		shared := filepath.Join(nm, "@x", "shared")
		writePackage(t, shared, `{"name":"@x/shared","dependencies":{"lib":"1"}}`, nil)
		writePackage(t, filepath.Join(shared, "node_modules", "lib"), `{"name":"lib","version":"2.0.0","license":"(MPL-2.0 OR Apache-2.0)","dependencies":{"dep":"1"},"peerDependencies":{"@types/lib":"*","absent":"*"}}`,
			map[string]string{"LICENSE": apache, "LICENSE-MPL": mplText})
		writePackage(t, filepath.Join(shared, "node_modules", "dep"), `{"name":"dep","version":"3.0.0","license":"MIT"}`, map[string]string{"LICENSE": mitText, "NOTICE.txt": "Copyright B"})
	}
	return root
}

func TestJSComponents(t *testing.T) {
	root := jsFixture(t)
	comps, err := jsComponents(root)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, c := range comps {
		var files []string
		for _, x := range c.texts {
			files = append(files, x.file)
			if strings.Contains(x.body, "Mozilla") {
				t.Errorf("%s ships %s, a license it is not used under", c.id(), x.file)
			}
		}
		got[c.id()] = strings.Join(c.licenses, ",") + " " + strings.Join(files, ",")
	}
	want := map[string]string{
		"vite 1.0.0": "MIT LICENSE.md", "rolldown 1.0.0": "MIT LICENSE",
		"lib 2.0.0": "Apache-2.0 LICENSE", "dep 3.0.0": "MIT LICENSE,NOTICE.txt",
	}
	if len(got) != len(want) {
		t.Fatalf("components %v, want %v", got, want)
	}
	for id, w := range want {
		if got[id] != w {
			t.Errorf("%s: %q, want %q", id, got[id], w)
		}
	}
	// A dependency without its license text, then one not installed.
	dep := filepath.Join(root, "apps/web/node_modules/@x/shared/node_modules/dep")
	if err := os.Remove(filepath.Join(dep, "LICENSE")); err != nil {
		t.Fatal(err)
	}
	if _, err := jsComponents(root); err == nil {
		t.Error("accepted a dependency without a license text")
	}
	if err := os.RemoveAll(dep); err != nil {
		t.Fatal(err)
	}
	if _, err := jsComponents(root); err == nil {
		t.Error("accepted a missing dependency")
	}
}

func TestSQLiteCovered(t *testing.T) {
	doc := "x\n## 1. Components linked into your program\n\n| Component |\n| --- |\n| [example.com/a](u) | v1 |\n| [SQLite `test_demovfs.c`](u) | -- |\n\n## 2. Tests\n| [example.com/b](u) |\n"
	if err := sqliteCovered(doc, map[string]bool{"example.com/a": true}); err != nil {
		t.Error(err)
	}
	if err := sqliteCovered(doc, nil); err == nil {
		t.Error("accepted an uncovered component")
	}
	if err := sqliteCovered("new layout", nil); err == nil {
		t.Error("accepted an unknown layout")
	}
}

// Every copyright line survives; equal texts appear once.
func TestRenderNotices(t *testing.T) {
	other := strings.Replace(mitText, "2020 A", "2021 B", 1)
	out := string(renderNotices([]component{
		{section: sectionGo, name: "a", version: "v1", licenses: []string{"MIT"}, texts: []licenseText{{"LICENSE", mitText}}},
		{section: sectionGo, name: "b", version: "v1", licenses: []string{"MIT"}, texts: []licenseText{{"LICENSE", mitText}}},
		{section: sectionGo, name: "c", version: "v1", licenses: []string{"MIT"}, texts: []licenseText{{"LICENSE", other}}},
	}))
	if strings.Count(out, "(c) 2020 A") != 1 || strings.Count(out, "(c) 2021 B") != 1 || !strings.Contains(out, "\na v1: LICENSE\nb v1: LICENSE\n") {
		t.Errorf("notices:\n%s", out)
	}
}

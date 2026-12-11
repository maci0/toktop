// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package repogate

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// moduleRoot is the directory holding go.mod, relative to this package.
const moduleRoot = "../.."

// modulePath is that module's import path, the prefix every intra-module
// import carries.
const modulePath = "github.com/maci0/toktop"

// dependencyTable is where every direct Go dependency records its reason. A
// module that appears in go.mod and in neither that file nor an import fails
// TestDirectDependenciesAreImported.
const dependencyTable = "docs/DEPENDENCIES.md"

// goModRequires returns every module go.mod requires, and the subset of those
// that carry no indirect marker. The marked-out set is what this tree chose
// rather than inherited: a tool directive marks its module indirect, and the
// dependency tests below read the unmarked set for that reason.
func goModRequires(t *testing.T) (all, direct []string) {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(moduleRoot, "go.mod"))
	if err != nil {
		t.Fatalf("read go.mod: %v", err)
	}
	inBlock := false
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		fields := []string(nil)
		switch {
		case line == "require (":
			inBlock = true
			continue
		case inBlock && line == ")":
			inBlock = false
			continue
		case strings.HasPrefix(line, "require "):
			fields = strings.Fields(strings.TrimPrefix(line, "require "))
		case inBlock && line != "" && !strings.HasPrefix(line, "//"):
			fields = strings.Fields(line)
		}
		if len(fields) == 0 {
			continue
		}
		all = append(all, fields[0])
		if !strings.Contains(line, "// indirect") {
			direct = append(direct, fields[0])
		}
	}
	if len(direct) == 0 {
		t.Fatal("go.mod parsed to no direct requires; the parser no longer understands the file")
	}
	return all, direct
}

// directRequires returns the modules go.mod requires without the indirect
// marker, which is the set this tree chose rather than inherited.
func directRequires(t *testing.T) []string {
	t.Helper()
	_, direct := goModRequires(t)
	return direct
}

// importedModules returns every import path in the module, test files
// included: a benchmark-only dependency is still a dependency.
func importedModules(t *testing.T) []string {
	t.Helper()
	var paths []string
	err := filepath.WalkDir(moduleRoot, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name := d.Name()
		if d.IsDir() {
			if path != moduleRoot && (strings.HasPrefix(name, ".") || name == "dist" || name == "node_modules") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(name, ".go") {
			return nil
		}
		fset := token.NewFileSet()
		file, err := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatalf("parse %s: %v", path, err)
		}
		for _, spec := range file.Imports {
			paths = append(paths, strings.Trim(spec.Path.Value, `"`))
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk module: %v", err)
	}
	return paths
}

func TestDirectDependenciesAreImported(t *testing.T) {
	imports := importedModules(t)
	documented := documentedNames(t)
	for _, module := range directRequires(t) {
		used := slices.ContainsFunc(imports, func(path string) bool {
			return path == module || strings.HasPrefix(path, module+"/")
		})
		if !used {
			t.Errorf("%s is required by go.mod and imported nowhere; remove it or import it", module)
		}
		if !documented[module] {
			t.Errorf("%s is required by go.mod and has no row in %s; record why it is here", module, dependencyTable)
		}
	}
}

// documentedModule is one row of the table in docs/DEPENDENCIES.md, or the
// empty string for a line that names no module.
func documentedModule(line string) string {
	cells := strings.Split(line, "|")
	if len(cells) < 2 {
		return ""
	}
	cell := strings.Trim(strings.TrimSpace(cells[1]), "`")
	first, _, _ := strings.Cut(cell, "/")
	if !strings.Contains(first, ".") || strings.ContainsAny(cell, " \t") {
		return ""
	}
	return cell
}

// documentedNames returns every name a table row in docs/DEPENDENCIES.md
// carries: the module, the tool coordinate or the Makefile pin, in whichever
// column that table puts it. A name the file only mentions in prose does not
// count. The license and the reason a reader checks a supply chain against
// live in the row, so a check that asks only whether the file mentions a name
// passes after the row carrying both has been deleted.
func documentedNames(t *testing.T) map[string]bool {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(moduleRoot, dependencyTable))
	if err != nil {
		t.Fatalf("read %s: %v", dependencyTable, err)
	}
	names := map[string]bool{}
	for _, line := range strings.Split(string(raw), "\n") {
		if !strings.HasPrefix(strings.TrimSpace(line), "|") {
			continue
		}
		for _, cell := range strings.Split(line, "|") {
			cell = strings.Trim(strings.TrimSpace(cell), "`")
			// A cell holding whitespace is prose: the license and the reason
			// columns. Only the bare name column names a package.
			if cell == "" || strings.ContainsAny(cell, " \t") {
				continue
			}
			names[cell] = true
		}
	}
	if len(names) == 0 {
		t.Fatalf("%s parsed to no table rows; the parser no longer understands the file", dependencyTable)
	}
	return names
}

func TestDependencyTableMatchesManifest(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join(moduleRoot, dependencyTable))
	if err != nil {
		t.Fatalf("read %s: %v", dependencyTable, err)
	}
	direct := directRequires(t)
	rows := 0
	for _, line := range strings.Split(string(raw), "\n") {
		module := documentedModule(line)
		if module == "" {
			continue
		}
		rows++
		if !slices.Contains(direct, module) {
			t.Errorf("%s is documented in %s but is not a direct require in go.mod", module, dependencyTable)
		}
	}
	if rows == 0 {
		t.Fatalf("%s parsed to no dependency rows; the parser no longer understands the file", dependencyTable)
	}
}

// The module's tiers, lowest first. A package may import a package in a
// strictly lower tier and nothing else: a lower layer reaching back up
// inverts the dependency direction and is what makes a tree hard to change,
// since the two packages then have to move together.
//
//	0  core              the types and helpers everything is written in terms of
//	1  logcfg            the audit-log vocabulary, below every package that logs
//	2  bearer, lockfile, procs, selfreload, agentusage
//	3  gpu, probe, provider, demo, selfupdate, ui
//	4  sysmon, ingest, agentwatch
//	5  remote, collector  the ssh client and the fan-in, over every engine-side package
//	6  cmd/toktop         the only package allowed to wire the rest together
//	7  repogate           the tests over the repository's own metadata, above the
//	                      packages whose metadata they read
//
// logcfg sits below its consumers rather than beside them: procs, gpu and
// ingest all reach for the redaction helpers, so a tier that held logcfg
// alongside them would be a layer importing sideways into itself.
var tiers = [][]string{
	{"internal/core"},
	{"internal/logcfg"},
	{"internal/bearer", "internal/lockfile", "internal/procs", "internal/selfreload", "agentusage"},
	{"internal/gpu", "internal/probe", "internal/provider", "internal/demo", "internal/selfupdate", "internal/ui"},
	{"internal/sysmon", "internal/ingest", "internal/agentwatch"},
	{"internal/remote", "internal/collector"},
	{"cmd/toktop"},
	{"internal/repogate"},
}

// tierOf maps every package in the module to its tier, and fails the test if
// a package is in none: a new package must be placed deliberately rather than
// inheriting a direction by omission.
func tierOf(t *testing.T) map[string]int {
	t.Helper()
	tier := make(map[string]int)
	for i, names := range tiers {
		for _, name := range names {
			tier[modulePath+"/"+name] = i
		}
	}
	for dir := range modulePackages(t) {
		if _, ok := tier[dir]; !ok {
			t.Errorf("package %q is in no tier; place it in tiers in deps_test.go", dir)
		}
	}
	return tier
}

// TestArchitectureMapCoversEveryPackage fails when a package in the tree has
// no entry in the architecture map, so the map answers "where does this go"
// for a package that actually exists. tiers is the enforcement; this is the
// document the two drift apart in, and a package named in neither is a package
// nobody placed.
func TestArchitectureMapCoversEveryPackage(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join(moduleRoot, "docs", "ARCHITECTURE.md"))
	if err != nil {
		t.Fatalf("read docs/ARCHITECTURE.md: %v", err)
	}
	for dir := range modulePackages(t) {
		rel := strings.TrimPrefix(dir, modulePath+"/")
		if !strings.Contains(string(raw), "`"+rel+"`") {
			t.Errorf("package %q is in no entry in docs/ARCHITECTURE.md; add it to the map", rel)
		}
	}
}

// importPathOf names a directory the walk handed back by its import path. The
// walk spells paths with the platform separator and echoes the root it was
// given verbatim, so on Windows the root arrives as "../.." and the path under
// it as "..\..\internal\core": a byte prefix test misses, and the leftover
// "..\..\internal\core" matches no tier and reads as a package nobody placed.
// Both sides are folded to slashes before the prefix comes off. The module
// root itself has no directory under the module path and names no package:
// the only Go programs are the packages below it, so it is reported as the
// bare module path rather than "modulePath/" for a stray .go file there.
func importPathOf(root, path string) string {
	rel := strings.TrimPrefix(filepath.ToSlash(path), filepath.ToSlash(root))
	rel = strings.TrimPrefix(rel, "/")
	if rel == "" {
		return modulePath
	}
	return modulePath + "/" + rel
}

// packageDirs returns every directory in the module holding Go files, named
// by its import path ("internal/remote", "cmd/toktop").
func packageDirs(root string) (map[string]bool, error) {
	dirs := make(map[string]bool)
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() {
			return nil
		}
		name := d.Name()
		if path != root && (strings.HasPrefix(name, ".") || name == "testdata" || name == "dist" || name == "node_modules") {
			return filepath.SkipDir
		}
		// The module root holds no package: see importPathOf. A .go file
		// there still registers under the bare module path, so the callers
		// fail it for having no tier instead of the walk skipping it.
		entries, err := os.ReadDir(path)
		if err != nil {
			return err
		}
		for _, e := range entries {
			if !e.IsDir() && strings.HasSuffix(e.Name(), ".go") {
				dirs[importPathOf(root, path)] = true
				return nil
			}
		}
		return nil
	})
	return dirs, err
}

// modulePackages returns every package in the module by import path, and
// fails the test when the walk found none: a walk that matches no directory
// leaves the tier and architecture-map checks with nothing to say, and both
// pass.
func modulePackages(t *testing.T) map[string]bool {
	t.Helper()
	dirs, err := packageDirs(moduleRoot)
	if err != nil {
		t.Fatalf("walk module: %v", err)
	}
	if len(dirs) == 0 {
		t.Fatal("the module walk found no package directory; the checks below would pass on an empty set")
	}
	return dirs
}

// TestImportsPointDownward fails when a package imports one at or above its
// own tier. Go forbids an import cycle, so this is what keeps a cycle from
// being broken by moving code sideways into a package that already depends
// on the caller.
func TestImportsPointDownward(t *testing.T) {
	tier := tierOf(t)
	err := filepath.WalkDir(moduleRoot, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if path != moduleRoot && strings.HasPrefix(d.Name(), ".") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(d.Name(), ".go") {
			return nil
		}
		dir := importPathOf(moduleRoot, filepath.Dir(path))
		from, ok := tier[dir]
		if !ok {
			return nil
		}
		fset := token.NewFileSet()
		file, err := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatalf("parse %s: %v", path, err)
		}
		for _, spec := range file.Imports {
			imported := strings.Trim(spec.Path.Value, `"`)
			if !strings.HasPrefix(imported, modulePath+"/") || imported == dir {
				// Not one of ours, or an external test package reaching
				// back into the package it sits beside.
				continue
			}
			to, ok := tier[imported]
			if !ok {
				t.Errorf("%s imports %q, which is in no tier; place it in tiers in deps_test.go", path, imported)
				continue
			}
			if to >= from {
				t.Errorf("%s (tier %d) imports %s (tier %d); a package may only import strictly lower tiers", path, from, imported, to)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk module: %v", err)
	}
}

// toolModules returns the module each `tool` directive in go.mod names. The
// directive spells a package inside the module (honnef.co/go/tools/cmd/
// staticcheck), so the module is the longest require in go.mod that is a
// prefix of the directive.
func toolModules(t *testing.T) []string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(moduleRoot, "go.mod"))
	if err != nil {
		t.Fatalf("read go.mod: %v", err)
	}
	requires, _ := goModRequires(t)
	var modules []string
	inBlock := false
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		fields := []string(nil)
		switch {
		case line == "tool (":
			inBlock = true
			continue
		case inBlock && line == ")":
			inBlock = false
			continue
		case strings.HasPrefix(line, "tool "):
			fields = strings.Fields(strings.TrimPrefix(line, "tool "))
		case inBlock && line != "" && !strings.HasPrefix(line, "//"):
			fields = strings.Fields(line)
		}
		if len(fields) == 0 {
			continue
		}
		pkg := fields[0]
		module := ""
		for _, require := range requires {
			if (pkg == require || strings.HasPrefix(pkg, require+"/")) && len(require) > len(module) {
				module = require
			}
		}
		if module == "" {
			t.Fatalf("tool directive %q names no module go.mod requires; a tool outside the module graph cannot be verified", pkg)
		}
		modules = append(modules, module)
	}
	return modules
}

func TestToolDirectivesAreDocumented(t *testing.T) {
	reasoned, err := os.ReadFile(filepath.Join(moduleRoot, dependencyTable))
	if err != nil {
		t.Fatalf("read %s: %v", dependencyTable, err)
	}
	tools := toolModules(t)
	if len(tools) == 0 {
		t.Fatal("go.mod parsed to no tool directives; the parser no longer understands the file")
	}
	for _, module := range tools {
		if !strings.Contains(string(reasoned), module) {
			t.Errorf("%s is run by a tool directive and has no entry in %s; record why it is here", module, dependencyTable)
		}
	}
}

// internalOnlyExports are the exported declarations under internal/ that no
// production file outside their own package names. Each is either a type a
// constructor returns (cmd obtains a *collector.Collector, never writes the
// type literal), a type whose methods carry the surface, or a value only
// tests read across packages. New members join this list with the reason
// spelled beside them, or they earn a production caller: an export nobody
// in production names is a second public surface nobody reviews.
var internalOnlyExports = map[string]string{
	"internal/agentwatch.Watcher":          "returned by New; cmd steps it without naming the type",
	"internal/bearer.CorrelationID":        "read by bearer.StatusError in-package; exported for the selfupdate non-200 paths that spelled it, now on RequestID, so no production file outside bearer names it",
	"internal/collector.Collector":         "returned by New; cmd holds it without naming the type",
	"internal/core.AgentRateWindow":        "read by collector, ui and fuzz tests; production windows on the unexported spelling inside core",
	"internal/core.CappedWriter":           "returned by NewCappedWriter; call sites hold it without naming the type",
	"internal/core.FoldCase":               "used by agentusage (published) path folds; counted here because agentusage files do not earn internal exports",
	"internal/core.LocaleEnvVars":          "read by cmd's env-name test beside the names this package parses",
	"internal/core.MaxEventTokens":         "used by agentusage samples; counted here because agentusage files do not earn internal exports",
	"internal/core.MaxSaneCtxMax":          "read by core tests and the provider fuzz listing beside the names it clamps; the ceiling SatCtxMax bounds to; production reads it through the SatCtxMax spelling inside core",
	"internal/core.MaxSanePowerW":          "read by gpu and core tests; production clamps on SatPower inside core",
	"internal/core.MaxSaneTokPS":           "the ceiling SatTokPS clamps to; production reads it through the Sat* spelling inside core",
	"internal/core.MaxSaneTTFTms":          "the ceiling SatTTFTms clamps to; production reads it through the Sat* spelling inside core",
	"internal/core.ModelNameMax":           "read by provider and remote tests; production clamps on the unexported spelling inside core",
	"internal/core.NewVirtualPacer":        "wrapped by agentusage.NewVirtualPacer for the published surface",
	"internal/core.ReplaceFold":            "used by agentusage redact; counted here because agentusage files do not earn internal exports",
	"internal/core.SatAddSpan":             "used by agentusage samples; counted here because agentusage files do not earn internal exports",
	"internal/core.StaleTempAge":           "read by core fs tests; production sweeps on the unexported spelling inside core",
	"internal/core.Ticker":                 "aliased as agentusage.Ticker on the published surface",
	"internal/core.VirtualPacer":           "aliased as agentusage.VirtualPacer on the published surface",
	"internal/lockfile.ClaimPrefix":        "read by lockfile tests for the staging sweep; production names it inside lockfile",
	"internal/logcfg.HomeHandler":          "wrapped by logcfg.New; no production file outside logcfg names it",
	"internal/logcfg.SwapLogger":           "returned by NewSwapLogger; holders keep the value without naming the type",
	"internal/procs.Sampler":               "returned by NewSampler; callers hold it as the value NewSampler built",
	"internal/remote.Discovery":            "returned by Discover; cmd ranges the result without naming the type",
	"internal/remote.ParseTarget":          "ParseTargets is the production entry; this singular helper is its per-target step",
	"internal/selfupdate.TokenEnv":         "read by cmd tests beside the names TokenEnvVars lists; production reads the pair through TokenEnvVars",
	"internal/selfupdate.TokenFallbackEnv": "read by cmd tests beside the names TokenEnvVars lists; production reads the pair through TokenEnvVars",
}

// TestInternalExportsAreUsedOrAllowlisted fails when an exported declaration
// under internal/ is named by no production file outside its own package
// and is not on the allowlist above. Export is this tree's only module
// boundary inside internal/: a symbol only its own package and tests name
// widens the surface every other package compiles against for no gain, and
// the fix is the narrower spelling (unexport, hide behind a constructor, or
// give the value a production reader), not a longer list.
func TestInternalExportsAreUsedOrAllowlisted(t *testing.T) {
	decls := internalExportedDecls(t)
	used := prodNamesOutsideDefiningPackage(t, decls)
	for _, d := range decls {
		key := d.pkg + "." + d.name
		if _, ok := internalOnlyExports[key]; ok {
			continue
		}
		if !used[d] {
			t.Errorf("%s is exported under internal/ but named by no production file outside %s; unexport it, hide it behind a constructor, or allowlist it in internalOnlyExports with the reason",
				key, d.pkg)
		}
	}
	for key := range internalOnlyExports {
		found := slices.ContainsFunc(decls, func(d exportDecl) bool {
			return d.pkg+"."+d.name == key
		})
		if !found {
			t.Errorf("internalOnlyExports allows %s, which no internal package declares exported any more; drop the row or restore the declaration", key)
		}
	}
}

type exportDecl struct {
	pkg  string
	name string
}

// internalExportedDecls lists every top-level exported func, type, var and
// const declared in a non-test file under internal/. Methods are out: a
// method's reach is its receiver type's, and the receiver is checked here.
func internalExportedDecls(t *testing.T) []exportDecl {
	t.Helper()
	var decls []exportDecl
	root := filepath.Join(moduleRoot, "internal")
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(d.Name(), ".go") || strings.HasSuffix(d.Name(), "_test.go") {
			return nil
		}
		rel, rerr := filepath.Rel(moduleRoot, path)
		if rerr != nil {
			t.Fatalf("relativize %s: %v", path, rerr)
		}
		pkgDir := filepath.ToSlash(filepath.Dir(rel))
		fset := token.NewFileSet()
		file, perr := parser.ParseFile(fset, path, nil, 0)
		if perr != nil {
			t.Fatalf("parse %s: %v", path, perr)
		}
		for _, decl := range file.Decls {
			switch g := decl.(type) {
			case *ast.FuncDecl:
				if g.Recv == nil && g.Name.IsExported() {
					decls = append(decls, exportDecl{pkgDir, g.Name.Name})
				}
			case *ast.GenDecl:
				for _, spec := range g.Specs {
					switch s := spec.(type) {
					case *ast.TypeSpec:
						if s.Name.IsExported() {
							decls = append(decls, exportDecl{pkgDir, s.Name.Name})
						}
					case *ast.ValueSpec:
						for _, n := range s.Names {
							if n.IsExported() {
								decls = append(decls, exportDecl{pkgDir, n.Name})
							}
						}
					}
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk internal: %v", err)
	}
	if len(decls) == 0 {
		t.Fatal("no exported declarations found under internal/; the walk no longer understands the tree")
	}
	return decls
}

// prodNamesOutsideDefiningPackage returns the set of internal exports whose
// name appears as an identifier in some non-test file outside the declaring
// package's directory. Identifier presence, not selector shape: a name the
// tree spells in production outside its home package is used, whatever
// syntax carries it. agentusage is published, not internal: a file there
// naming an internal export is a leak the published-surface test already
// fails, so it does not count as the use that earns an export.
func prodNamesOutsideDefiningPackage(t *testing.T, decls []exportDecl) map[exportDecl]bool {
	t.Helper()
	byPkg := map[string]map[string]bool{}
	for _, d := range decls {
		if byPkg[d.pkg] == nil {
			byPkg[d.pkg] = map[string]bool{}
		}
		byPkg[d.pkg][d.name] = true
	}
	used := map[string]bool{}
	walk := func(base string) error {
		return filepath.WalkDir(base, func(path string, d os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() || !strings.HasSuffix(d.Name(), ".go") || strings.HasSuffix(d.Name(), "_test.go") {
				return nil
			}
			rel, rerr := filepath.Rel(moduleRoot, path)
			if rerr != nil {
				t.Fatalf("relativize %s: %v", path, rerr)
			}
			dir := filepath.ToSlash(filepath.Dir(rel))
			fset := token.NewFileSet()
			file, perr := parser.ParseFile(fset, path, nil, 0)
			if perr != nil {
				t.Fatalf("parse %s: %v", path, perr)
			}
			ast.Inspect(file, func(n ast.Node) bool {
				id, ok := n.(*ast.Ident)
				if !ok {
					return true
				}
				for pkgDir, set := range byPkg {
					if dir == pkgDir || !set[id.Name] {
						continue
					}
					used[pkgDir+"."+id.Name] = true
				}
				return true
			})
			return nil
		})
	}
	if err := walk(filepath.Join(moduleRoot, "internal")); err != nil {
		t.Fatalf("walk internal for uses: %v", err)
	}
	if err := walk(filepath.Join(moduleRoot, "cmd")); err != nil {
		t.Fatalf("walk cmd for uses: %v", err)
	}
	out := map[exportDecl]bool{}
	for _, d := range decls {
		if used[d.pkg+"."+d.name] {
			out[d] = true
		}
	}
	return out
}

// isCommitSHA reports whether ref is a full 40-character lowercase hex commit
// id, the only action ref that names one immutable tree. A tag or a branch is
// a name the publisher can move, and a run resolves it at dispatch time.
func isCommitSHA(ref string) bool {
	if len(ref) != 40 {
		return false
	}
	for _, r := range ref {
		if (r < '0' || r > '9') && (r < 'a' || r > 'f') {
			return false
		}
	}
	return true
}

// TestWorkflowActionsAreCommitPinned fails when a workflow uses an action by
// tag or branch. Every third-party action in these workflows is a package a
// release depends on: it runs with the job's token and its network, so a moved
// ref changes what CI executes without a review. A local action (a path under
// this repository) names no ref and is left alone.
func TestWorkflowActionsAreCommitPinned(t *testing.T) {
	pinned := 0
	for _, path := range workflowFiles(t) {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read %s: %v", path, err)
		}
		for number, line := range strings.Split(string(raw), "\n") {
			_, after, ok := strings.Cut(line, "uses:")
			if !ok {
				continue
			}
			// The version a reader wants trails the coordinate as a comment;
			// GitHub resolves the ref alone.
			if hash := strings.Index(after, "#"); hash >= 0 {
				after = after[:hash]
			}
			value := strings.Trim(strings.TrimSpace(after), `"'`)
			if value == "" {
				continue
			}
			if strings.HasPrefix(value, "./") || strings.HasPrefix(value, "docker://") {
				continue
			}
			action, ref, ok := strings.Cut(value, "@")
			if !ok {
				t.Errorf("%s:%d uses %s with no ref; name the commit", filepath.Base(path), number+1, value)
				continue
			}
			if !isCommitSHA(ref) {
				t.Errorf("%s:%d uses %s at %q, a tag or a branch; pin the 40-character commit id", filepath.Base(path), number+1, action, ref)
				continue
			}
			pinned++
		}
	}
	if pinned == 0 {
		t.Fatal("no pinned action ref found in the workflows; the parser no longer understands them")
	}
}

// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package repogate

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// makeVars returns the `NAME := value` assignments in the Makefile. The
// version pins live in those assignments, so a recipe names its tool through
// one and a recipe that grows a bare package name is the drift to catch.
func makeVars(t *testing.T) map[string]string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(moduleRoot, "Makefile"))
	if err != nil {
		t.Fatalf("read Makefile: %v", err)
	}
	vars := map[string]string{}
	for _, line := range strings.Split(string(raw), "\n") {
		name, value, ok := strings.Cut(line, " := ")
		if !ok {
			continue
		}
		name = strings.TrimSpace(name)
		if name == "" || strings.ContainsAny(name, " \t$") {
			continue
		}
		vars[name] = strings.TrimSpace(value)
	}
	if len(vars) == 0 {
		t.Fatal("the Makefile parsed to no assignments; the parser no longer understands the file")
	}
	return vars
}

// expandVars substitutes $(NAME) with the assignment makeVars read, and keeps
// going through the value it substituted until none is left, so a pin defined
// in terms of another (`BIOME := @biomejs/biome@$(BIOME_VERSION)`) arrives
// expanded rather than carrying the inner reference into the gates below.
// Anything it cannot resolve is left alone so the caller can name it. The
// bound is a backstop against two assignments naming each other.
func expandVars(s string, vars map[string]string) string {
	for range maxVarDepth {
		expanded := expandVarsOnce(s, vars)
		if expanded == s {
			return s
		}
		s = expanded
	}
	return s
}

// maxVarDepth bounds how many times expandVars follows a chain of assignments
// before it gives up on a cycle.
const maxVarDepth = 16

func expandVarsOnce(s string, vars map[string]string) string {
	var out strings.Builder
	for {
		before, after, found := strings.Cut(s, "$(")
		out.WriteString(before)
		if !found {
			return out.String()
		}
		name, rest, closed := strings.Cut(after, ")")
		if !closed {
			out.WriteString("$(" + after)
			return out.String()
		}
		if value, ok := vars[name]; ok {
			out.WriteString(value)
		} else {
			out.WriteString("$(" + name + ")")
		}
		s = rest
	}
}

// fetchedTool is one tool a recipe pulls from a registry or a proxy while the
// recipe runs: the file and line it came from, and the coordinate the recipe
// names.
type fetchedTool struct {
	source string
	line   string
	tool   string
}

// allFetchedTools returns every tool the Makefile and the CI workflows fetch.
// A job that runs a package by coordinate is a dependency of this tree whether
// the recipe is a Makefile target or a step, so both are scanned by the same
// two gates below.
func allFetchedTools(t *testing.T) []fetchedTool {
	t.Helper()
	return append(fetchedTools(t), workflowFetchedTools(t)...)
}

// fetchedTools returns every tool in the Makefile a recipe fetches, in the
// order the recipes spell them. `go run` resolves through the module proxy,
// `bunx` through the npm registry and `uvx` through PyPI, so each is a package
// this tree takes a dependency on at build time.
func fetchedTools(t *testing.T) []fetchedTool {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(moduleRoot, "Makefile"))
	if err != nil {
		t.Fatalf("read Makefile: %v", err)
	}
	vars := makeVars(t)
	var fetched []fetchedTool
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(expandVars(line, vars))
		source := "Makefile"
		// A recipe line may start with the silent `@`, so every launcher is
		// matched with it stripped.
		launch := func(i int) string { return strings.TrimPrefix(fields[i], "@") }
		for i, field := range fields {
			// `uvx` takes uv's own flags before the coordinate (`uvx -q
			// yamllint@1.38.0`), so the tool is the first field after it that
			// is not one. Read before the i == 0 guard below, because a recipe
			// is allowed to start with the launcher.
			if launch(i) == "uvx" {
				for _, next := range fields[i+1:] {
					if strings.HasPrefix(next, "-") {
						continue
					}
					fetched = append(fetched, fetchedTool{source: source, line: line, tool: next})
					break
				}
				continue
			}
			// `bunx` is a launcher like `uvx`, so it is read before the guard
			// below for the same reason: a recipe is allowed to start with
			// the launcher, and `bunx $(BIOME) check` is exactly that shape.
			// `bun x` is the same launcher spelled as a subcommand of the
			// `bun` binary (the form the recipes use, since not every bun
			// install ships the bunx shim), so it is read the same way.
			if launch(i) == "bunx" && i+1 < len(fields) {
				fetched = append(fetched, fetchedTool{source: source, line: line, tool: fields[i+1]})
				continue
			}
			if launch(i) == "bun" && i+2 < len(fields) && fields[i+1] == "x" {
				fetched = append(fetched, fetchedTool{source: source, line: line, tool: fields[i+2]})
				continue
			}
			if i == 0 || i+1 >= len(fields) {
				continue
			}
			// `$(GO) run` fetches through the module proxy. A bare `run` after
			// an ordinary word is a recipe running something local, or the
			// prose of a target's help line. `go run` takes flags of its own
			// before the package, and the recipes put them there: the module
			// flags and the build tags the tree pins live in variables, and
			// GOTAGS spells its value as `$(strip $(TAGS) $(ZONE_TAG))`, whose
			// parens expandVars cannot close. A field still carrying one is a
			// fragment of a function call rather than a word the recipe
			// passes, so the coordinate is the first field after the flags
			// with no paren in it. A field naming a path inside the module is
			// the tree running its own code, and the rest of that line are its
			// arguments.
			if field == "run" && strings.HasPrefix(fields[i-1], "$(") {
				for _, next := range fields[i+1:] {
					// A quoted word carries its quote with it (`-tags "..."`
					// is one field), so the class is read off the word
					// without it.
					next = strings.Trim(next, `"`)
					if strings.HasPrefix(next, "-") || strings.ContainsAny(next, "()") {
						continue
					}
					if !strings.HasPrefix(next, "./") {
						fetched = append(fetched, fetchedTool{source: source, line: line, tool: next})
					}
					break
				}
			}
		}
	}
	if len(fetched) == 0 {
		t.Fatal("the Makefile parsed to no tool invocations; the parser no longer understands the file")
	}
	return fetched
}

// toolCoordinate splits a fetched coordinate into its package name and the
// version it pins. npm and the Go proxy spell the separator `@`, uv spells it
// `==`, so both count; without a separator the recipe resolved whatever the
// registry served that minute, which is the thing the callers below refuse.
// An npm scope opens with `@` (`@biomejs/biome@2.5.14`), so the separator is
// the last one: cutting at the first splits the scope off and hands the caller
// a coordinate with no name, which then matches any document at all.
func toolCoordinate(coord string) (name, version string, pinned bool) {
	if at := strings.LastIndex(coord, "@"); at > 0 {
		return coord[:at], coord[at+1:], true
	}
	if name, version, ok := strings.Cut(coord, "=="); ok {
		return name, version, true
	}
	return coord, "", false
}

// workflowFiles returns the workflow YAML under .github/workflows, the same
// set the Makefile's WORKFLOWS wildcard names. A job runs with the
// permissions, the environment and the network a workflow gives it, so a
// package a step fetches is as much a dependency as one a recipe fetches.
//
// GitHub Actions reads both extensions, so both are globbed: a workflow
// renamed to .yaml still runs on the job's token, and a gate that read only
// .yml would stop holding the one file that now says what CI executes. A
// `uses:` on a tag would pass a run that no longer reads it.
func workflowFiles(t *testing.T) []string {
	t.Helper()
	var paths []string
	for _, pattern := range []string{"*.yml", "*.yaml"} {
		found, err := filepath.Glob(filepath.Join(moduleRoot, ".github", "workflows", pattern))
		if err != nil {
			t.Fatalf("glob workflows: %v", err)
		}
		paths = append(paths, found...)
	}
	slices.Sort(paths)
	if len(paths) == 0 {
		t.Fatal("no workflow files under .github/workflows; the gate below would pass on an empty set")
	}
	return paths
}

// workflowFetchedTools returns every tool a workflow step pulls from a
// registry while the job runs. `go run` and `go install name@version` resolve
// through the module proxy, `bunx` and `npx` through the npm registry, `uvx`
// and `pip install` through PyPI. A `go install` without a version is not
// matched: `go install tool` names the tool directive in go.mod, which the
// module graph already pins.
func workflowFetchedTools(t *testing.T) []fetchedTool {
	t.Helper()
	var fetched []fetchedTool
	for _, path := range workflowFiles(t) {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read %s: %v", path, err)
		}
		for number, line := range strings.Split(string(raw), "\n") {
			line = strings.TrimSpace(line)
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			fields := strings.Fields(line)
			add := func(i int, coord string) {
				if coord == "" {
					return
				}
				fetched = append(fetched, fetchedTool{
					source: fmt.Sprintf(".github/workflows/%s:%d", filepath.Base(path), number+1),
					line:   line,
					tool:   coord,
				})
			}
			for i, field := range fields {
				// The launchers that take flags of their own before the
				// coordinate: the first field after the launcher that is not
				// a flag is the package.
				for _, launcher := range []string{"uvx", "bunx", "npx"} {
					if field == launcher {
						for _, next := range fields[i+1:] {
							if strings.HasPrefix(next, "-") {
								continue
							}
							add(i, next)
							break
						}
					}
				}
				// `bun x` is `bunx` spelled as a subcommand, fetched the
				// same way through the npm registry.
				if field == "bun" && i+2 < len(fields) && fields[i+1] == "x" {
					add(i, fields[i+2])
				}
				// `pip install` names its package after a run of flags, the
				// same shape as the launchers above. A requirements file is
				// not a coordinate: `uv pip install -r file` installs what
				// the file pins, and the file is the place that is checked.
				if (field == "pip" || field == "pip3") && i+1 < len(fields) && fields[i+1] == "install" {
					rest := fields[i+2:]
					for j := 0; j < len(rest); j++ {
						if rest[j] == "-r" || rest[j] == "--requirement" {
							j++
							continue
						}
						if strings.HasPrefix(rest[j], "-") {
							continue
						}
						add(i, rest[j])
						break
					}
				}
				if field != "go" || i+2 >= len(fields) {
					continue
				}
				switch fields[i+1] {
				case "run":
					add(i, fields[i+2])
				case "install":
					if strings.Contains(fields[i+2], "@") {
						add(i, fields[i+2])
					}
				}
			}
		}
	}
	return fetched
}

// TestToolPinsAreExact fails when a recipe fetches a tool without naming a
// version: `go run` without @version resolves whatever the proxy serves that
// minute, and `bunx` without @version installs the latest release. A pin held
// in an assignment counts, because that is where the version pins live.
func TestToolPinsAreExact(t *testing.T) {
	for _, f := range allFetchedTools(t) {
		_, version, ok := toolCoordinate(f.tool)
		if !ok || version == "" || strings.ContainsAny(version, "$ ") {
			t.Errorf("%s fetches a tool without a version: %s; pin it in a variable above the recipe", f.source, f.line)
		}
	}
}

// TestFetchedToolsAreDocumented is the other half of the pin: the coordinate
// has to appear in the dependency table, or the package lands with a version
// nobody recorded a reason for. A row here costs one line, and it is what a
// reader of the table has to check a supply chain against.
func TestFetchedToolsAreDocumented(t *testing.T) {
	documented := documentedNames(t)
	for _, f := range allFetchedTools(t) {
		module, _, _ := toolCoordinate(f.tool)
		if module == "" {
			t.Errorf("%s fetches %q, which names no package; the check below would match every document", f.source, f.tool)
			continue
		}
		if !documented[module] {
			t.Errorf("%s fetches %s and it has no row in %s; record why it is here", f.source, module, dependencyTable)
		}
	}
}

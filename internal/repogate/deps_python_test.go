// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package repogate

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// pythonPin is one requirement line in a requirements file under scripts/,
// with the count of sha256 hashes written on the lines that continue it.
type pythonPin struct {
	file    string
	name    string
	version string
	hashes  int
}

// pythonPinRecords returns every pin in the requirements files under
// scripts/, each with its version and the hashes on its continuation lines.
// Both files, because a package that moves from runtime to tooling is still a
// pin the gates below have to account for.
func pythonPinRecords(t *testing.T) []pythonPin {
	t.Helper()
	var pins []pythonPin
	for _, file := range []string{"requirements.txt", "requirements-dev.txt"} {
		raw, err := os.ReadFile(filepath.Join(moduleRoot, "scripts", file))
		if err != nil {
			t.Fatalf("read scripts/%s: %v", file, err)
		}
		for _, line := range strings.Split(string(raw), "\n") {
			// A backslash continues the requirement onto the next line, and
			// it is how every hash in these files is attached. The
			// continuation itself is the line after this one, so the marker
			// goes and the line is read as the requirement it belongs to.
			line = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(line), `\`))
			// Comments carry the reason a pin is there; `-r` pulls in the
			// other file, whose pins this walks directly.
			if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "-r ") {
				continue
			}
			if strings.HasPrefix(line, "--") {
				// A `--hash` continues the pin above it. Any other option
				// is an install instruction with no pin to continue, so
				// there is nothing to attribute it to.
				if strings.HasPrefix(line, "--hash=") && len(pins) > 0 {
					pins[len(pins)-1].hashes++
				}
				continue
			}
			name, version, exact := strings.Cut(line, "==")
			name, version = strings.TrimSpace(name), strings.TrimSpace(version)
			if !exact || name == "" || version == "" || strings.ContainsAny(name+version, " \t") {
				t.Fatalf("scripts/%s: %q is not an exact name==version pin; a range or a bare name lets the index choose what gets installed", file, line)
			}
			pins = append(pins, pythonPin{file: file, name: name, version: version})
		}
	}
	if len(pins) == 0 {
		t.Fatal("the requirements files parsed to no pins; the parser no longer understands them")
	}
	return pins
}

// pythonPins returns the distribution name of every pin in the requirements
// files under scripts/.
func pythonPins(t *testing.T) []string {
	t.Helper()
	records := pythonPinRecords(t)
	names := make([]string, 0, len(records))
	for _, pin := range records {
		names = append(names, pin.name)
	}
	return names
}

// TestPythonPinsAreExactAndHashed fails when a pin in scripts/ is not an
// exact name==version, or carries no sha256 hash line. A hash is what makes
// a registry swap of that file fail the install, and the Makefile installs
// with --require-hashes, so an unhashed pin fails at install time too: this
// test names it at review time instead. Every pin is hashed, including the
// per-platform wheels, which list every wheel for the interpreter
// .python-version pins. Neither failure was caught before: pythonPins read
// a range as part of the distribution's name, so a pin that had drifted to
// `>=` only tripped the documentation check by accident, and nothing in the
// run looked at the hash lines at all, so the claim in docs/DEPENDENCIES.md
// that the packages are hashed had no gate under it.
func TestPythonPinsAreExactAndHashed(t *testing.T) {
	records := pythonPinRecords(t)
	for _, pin := range records {
		if pin.hashes == 0 {
			t.Errorf("scripts/%s: %s==%s carries no --hash=sha256 line; hash every wheel uv can select for the pinned interpreter, or --require-hashes refuses the install", pin.file, pin.name, pin.version)
		}
	}
}

func TestPythonPinsAreDocumented(t *testing.T) {
	reasoned, err := os.ReadFile(filepath.Join(moduleRoot, dependencyTable))
	if err != nil {
		t.Fatalf("read %s: %v", dependencyTable, err)
	}
	for _, name := range pythonPins(t) {
		if !strings.Contains(string(reasoned), name) {
			t.Errorf("%s is pinned by a requirements file and has no entry in %s; record why it is here", name, dependencyTable)
		}
	}
}

// pythonLicenseRow returns the line of the Python table in the dependency
// table that names this pin, or "" when none does. The row is what a reader
// checks a supply chain against, and a pin named only in prose carries no
// license at all.
func pythonLicenseRow(t *testing.T, pin string) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(moduleRoot, dependencyTable))
	if err != nil {
		t.Fatalf("read %s: %v", dependencyTable, err)
	}
	for _, line := range strings.Split(string(raw), "\n") {
		if !strings.HasPrefix(strings.TrimSpace(line), "|") {
			continue
		}
		// The pin names the row. A trailing " (...)" is tolerated so a row can
		// carry the version or a note beside the name without the lookup
		// below having to know how it was spelled.
		first := strings.Trim(strings.TrimSpace(strings.Split(line, "|")[1]), "`")
		if first == pin || strings.HasPrefix(first, pin+" (") {
			return line
		}
	}
	return ""
}

// licenseIdentifiers matches an SPDX identifier in a cell of the table:
// MIT, BSD-3-Clause, Apache-2.0, GPL-3.0-or-later, LGPL-3.0, MPL-2.0, PSF-2.0
// and the "A OR B" form. It is deliberately loose about the version suffix --
// the point is that a license is named at all, not that the number matches.
var licenseIdentifiers = regexp.MustCompile(`\b(?:A?GPL|LGPL|MPL|MIT|BSD|Apache|PSF|ISC)[-\w.]*`)

// TestPythonPinsRecordALicense fails when a pin in scripts/ has a row in the
// dependency table naming it with no license beside it.
//
// The gap it closes is one this tree already fell into: yamllint was recorded
// as LGPL-2.1 while its installed metadata says GPL-3.0-or-later, and no gate
// read that column. TestPythonPinsAreDocumented only asks whether the name
// appears anywhere in the file, so a weaker copyleft identifier sat there
// indefinitely -- and a weaker identifier is the one kind of license error a
// reader cannot catch by reading the file, because the file is what they read.
//
// The table is the source of truth rather than the installed metadata: the
// env under dist/ is not built for a bare `go test`, and a gate that needed it
// would stop being a gate.
//
// Ceiling: this checks that a license is NAMED, not that it is the right one,
// so downgrading an identifier to a weaker one (yamllint to LGPL-2.1) passes
// here. Comparing against the installed metadata would catch that, but it
// needs the dist/ env, which a bare `go test` does not have. That comparison
// runs in `make scripts-check` instead, where the env is guaranteed to
// exist: scripts/check_python_licenses.py diffs the table's license column
// against each pin's .dist-info METADATA (ty==1.3.0 is MIT there, not the
// MIT OR Apache-2.0 this table once claimed).
func TestPythonPinsRecordALicense(t *testing.T) {
	records := pythonPinRecords(t)
	if len(records) == 0 {
		t.Fatal("the requirements files parsed to no pins; the parser no longer understands them")
	}
	for _, pin := range records {
		row := pythonLicenseRow(t, pin.name)
		if row == "" {
			t.Errorf("scripts/%s: %s==%s has no row in %s; the pin needs a license beside it", pin.file, pin.name, pin.version, dependencyTable)
			continue
		}
		cells := strings.Split(row, "|")
		// A table row splits with an empty cell on either side of the
		// delimiters, so the license is the third cell, not the second. Only
		// it is read: the fourth is prose, and a reason that happens to
		// contain a word like "Apache" would otherwise pass a row that names
		// no license.
		if len(cells) < 3 || !licenseIdentifiers.MatchString(cells[2]) {
			t.Errorf("scripts/%s: %s==%s has a row in %s naming no license: %s", pin.file, pin.name, pin.version, dependencyTable, strings.TrimSpace(row))
		}
	}
}

// pythonImport matches a top-level import in a file under scripts/, at any
// indentation so the deferred imports inside a function count, and
// captures the module both `import x` and `from x import y` name.
var pythonImport = regexp.MustCompile(`(?m)^[ \t]*(?:from[ \t]+([A-Za-z_][A-Za-z0-9_]*)|import[ \t]+([A-Za-z_][A-Za-z0-9_]*))`)

// pythonModuleNames returns every top-level module a file under scripts/
// imports, the standard library included: a pin that is neither here nor in
// pythonClosure is a package this tree installs and never reaches for.
func pythonModuleNames(t *testing.T) map[string]bool {
	t.Helper()
	root := filepath.Join(moduleRoot, "scripts")
	names := map[string]bool{}
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".py") {
			return err
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for _, match := range pythonImport.FindAllStringSubmatch(string(raw), -1) {
			name := match[1]
			if name == "" {
				name = match[2]
			}
			names[name] = true
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk scripts: %v", err)
	}
	if len(names) == 0 {
		t.Fatal("scripts/ parsed to no imports; the matcher no longer understands the files")
	}
	return names
}

// pythonImportNames is the top-level module a distribution in
// scripts/requirements.txt is imported under, for the pins whose distribution
// name is not the name a file writes. An empty value is the identity, so a pin
// whose import name matches needs no entry.
var pythonImportNames = map[string]string{
	"pillow": "PIL",
}

// pythonImportName is the top-level module a distribution is imported under.
func pythonImportName(distribution string) string {
	if module, ok := pythonImportNames[distribution]; ok {
		return module
	}
	return distribution
}

// pythonClosure is the runtime pin a distribution in scripts/requirements.txt
// is required by, for the pins no file in scripts/ imports itself. The install
// runs --no-deps, so a pin nothing imports has to be spelled out here or it is
// a package the tree fetches from PyPI and never runs. Empty while every pin
// is imported by a file under scripts/ itself: wcwidth sat here until the
// screenshot renderer measured a capture row in display columns, and pyte,
// whose pin it was, has always been imported directly.
var pythonClosure = map[string]string{}

// TestPythonRuntimePinsAreUsed fails when scripts/requirements.txt pins a
// distribution nothing under scripts/ imports and nothing in pythonClosure
// accounts for. The Go side has this gate for the direct require block
// (TestDirectDependenciesAreImported); the Python side had only the
// documentation check, so a pin outlived the import that needed it and kept
// being installed from the index.
func TestPythonRuntimePinsAreUsed(t *testing.T) {
	runtime, err := os.ReadFile(filepath.Join(moduleRoot, "scripts", "requirements.txt"))
	if err != nil {
		t.Fatalf("read scripts/requirements.txt: %v", err)
	}
	var pins []string
	for _, line := range strings.Split(string(runtime), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "-r ") || strings.HasPrefix(line, "--") {
			continue
		}
		name, _, _ := strings.Cut(line, "==")
		if name = strings.TrimSpace(name); name != "" {
			pins = append(pins, name)
		}
	}
	if len(pins) == 0 {
		t.Fatal("scripts/requirements.txt parsed to no pins; the parser no longer understands it")
	}
	pinned := make(map[string]bool, len(pins))
	for _, name := range pins {
		pinned[name] = true
	}
	imported := pythonModuleNames(t)
	for _, name := range pins {
		if imported[pythonImportName(name)] {
			continue
		}
		if _, inClosure := pythonClosure[name]; inClosure {
			continue
		}
		t.Errorf("%s is pinned by scripts/requirements.txt and imported nowhere under scripts/; remove the pin or record it in pythonClosure as a requirement of the pin that needs it", name)
	}
	for name, module := range pythonImportNames {
		if !pinned[name] {
			t.Errorf("pythonImportNames names %s, which scripts/requirements.txt no longer pins", name)
		}
		if !imported[module] {
			t.Errorf("pythonImportNames maps %s to %s, which nothing under scripts/ imports", name, module)
		}
		if strings.EqualFold(name, module) {
			t.Errorf("pythonImportNames maps %s to %s, which is the same name; the pin needs no entry", name, module)
		}
	}
	for name, requiredBy := range pythonClosure {
		if !pinned[name] {
			t.Errorf("pythonClosure names %s, which scripts/requirements.txt no longer pins", name)
		}
		if !pinned[requiredBy] {
			t.Errorf("pythonClosure says %s is required by %s, which scripts/requirements.txt no longer pins", name, requiredBy)
		}
		if imported[name] {
			t.Errorf("pythonClosure says %s is required by %s, but scripts/ imports %s directly", name, requiredBy, name)
		}
	}
}

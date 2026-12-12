package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// cliSpecEnv is a config-free environment. schema must not need a home, a
// credential, or a network, and the snapshot test must not inherit a
// TOKTOP_* value that changes the run.
func cliSpecEnv(t *testing.T) []string {
	t.Helper()
	return []string{
		"PATH=" + os.Getenv("PATH"),
		"HOME=" + t.TempDir(),
		"NO_COLOR=1",
	}
}

func buildToktop(t *testing.T) string {
	t.Helper()
	name := "toktop"
	if runtime.GOOS == "windows" {
		name += ".exe" // exec runs only a path with a PATHEXT extension there
	}
	bin := filepath.Join(t.TempDir(), name)
	if out, err := exec.Command("go", "build", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}
	return bin
}

func runToktop(t *testing.T, bin string, args ...string) (stdout, stderr string, code int) {
	t.Helper()
	cmd := exec.Command(bin, args...)
	cmd.Env = cliSpecEnv(t)
	var outBuf, errBuf bytes.Buffer
	cmd.Stdout = &outBuf
	cmd.Stderr = &errBuf
	err := cmd.Run()
	if err != nil {
		var exitErr *exec.ExitError
		if !errors.As(err, &exitErr) {
			t.Fatalf("%v: %v\nstderr: %s", args, err, errBuf.String())
		}
		code = exitErr.ExitCode()
	}
	return outBuf.String(), errBuf.String(), code
}

func TestSchemaDocument(t *testing.T) {
	bin := buildToktop(t)
	stdout, stderr, code := runToktop(t, bin, "schema")
	if code != 0 {
		t.Fatalf("schema exit = %d, want 0\nstderr: %s", code, stderr)
	}
	if strings.TrimSpace(stderr) != "" {
		t.Fatalf("schema stderr = %q, want silence", stderr)
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(stdout), &doc); err != nil {
		t.Fatalf("schema stdout is not JSON: %v\n%s", err, stdout)
	}
	for _, key := range []string{"clispec", "name", "version", "output", "global_args", "commands", "errors"} {
		if _, ok := doc[key]; !ok {
			t.Errorf("schema missing %q", key)
		}
	}
	if doc["clispec"] != "0.3" || doc["name"] != "toktop" {
		t.Fatalf("identity = %v %v, want clispec 0.3 name toktop", doc["clispec"], doc["name"])
	}
	if _, bad := doc["command_layout"]; bad {
		t.Error("schema still carries command_layout")
	}
	verOut, _, verCode := runToktop(t, bin, "version")
	if verCode != 0 {
		t.Fatalf("version exit = %d", verCode)
	}
	fields := strings.Fields(verOut)
	if len(fields) < 2 || doc["version"] != fields[1] {
		t.Fatalf("schema version = %v, version command = %q", doc["version"], verOut)
	}
	output, _ := doc["output"].(map[string]any)
	if output["tty"] != "text" || output["piped"] != "json" {
		t.Fatalf("output = %v, want tty text and piped json", doc["output"])
	}
	raw, _ := json.Marshal(doc["global_args"])
	if !strings.Contains(string(raw), `"--output"`) || !strings.Contains(string(raw), `"auto"`) {
		t.Fatalf("global_args missing --output auto: %s", raw)
	}
	cmds, _ := doc["commands"].([]any)
	if len(cmds) == 0 {
		t.Fatal("schema commands is empty")
	}
	sawTTY := false
	for _, c := range cmds {
		cmd, _ := c.(map[string]any)
		for _, key := range []string{"name", "description", "effects"} {
			if cmd[key] == "" || cmd[key] == nil {
				t.Errorf("command %v missing %s", cmd["name"], key)
			}
		}
		if cmd["requires_tty"] == true {
			sawTTY = true
		}
		if _, nested := cmd["subcommands"]; nested {
			t.Errorf("%v still has subcommands", cmd["name"])
		}
	}
	if !sawTTY {
		t.Error("no command declares requires_tty")
	}
	errs, _ := doc["errors"].([]any)
	codes := map[string]float64{}
	for _, e := range errs {
		er, _ := e.(map[string]any)
		kind, _ := er["kind"].(string)
		codes[kind] = er["exit_code"].(float64)
	}
	if codes["usage"] != 2 || codes["failure"] != 1 || codes["tty_required"] != 4 {
		t.Fatalf("error codes = %v", codes)
	}

	filtered, _, fcode := runToktop(t, bin, "schema", "snapshot")
	if fcode != 0 {
		t.Fatalf("schema snapshot exit = %d", fcode)
	}
	var one map[string]any
	if err := json.Unmarshal([]byte(filtered), &one); err != nil {
		t.Fatalf("filtered schema: %v", err)
	}
	got, _ := one["commands"].([]any)
	if len(got) != 1 {
		t.Fatalf("schema snapshot commands = %d, want 1", len(got))
	}
	name, _ := got[0].(map[string]any)["name"].(string)
	if name != "snapshot" {
		t.Fatalf("filtered command = %q", name)
	}

	// -o text does not change the success bytes: schema is JSON in every mode.
	textOut, _, textCode := runToktop(t, bin, "-o", "text", "schema")
	if textCode != 0 {
		t.Fatalf("-o text schema exit = %d", textCode)
	}
	if !json.Valid([]byte(textOut)) {
		t.Fatalf("-o text schema is not JSON:\n%s", textOut)
	}
}

func TestSchemaUnknownPath(t *testing.T) {
	bin := buildToktop(t)
	stdout, stderr, code := runToktop(t, bin, "-o", "json", "schema", "no-such")
	if code != exitUsage {
		t.Fatalf("exit = %d, want %d\nstderr: %s", code, exitUsage, stderr)
	}
	if strings.TrimSpace(stdout) != "" {
		t.Fatalf("stdout = %q, want empty", stdout)
	}
	var doc struct {
		Error struct {
			Kind    string `json:"kind"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal([]byte(lastLine(stderr)), &doc); err != nil {
		t.Fatalf("envelope: %v\n%s", err, stderr)
	}
	if doc.Error.Kind != "usage" || !strings.Contains(doc.Error.Message, "no-such") {
		t.Fatalf("error = %+v", doc.Error)
	}
}

func TestUsageJSONEnvelope(t *testing.T) {
	bin := buildToktop(t)
	stdout, stderr, code := runToktop(t, bin, "-o", "json", "--interval", "0")
	if code != exitUsage {
		t.Fatalf("exit = %d, want %d\nstderr: %s", code, exitUsage, stderr)
	}
	if strings.TrimSpace(stdout) != "" {
		t.Fatalf("stdout = %q, want empty", stdout)
	}
	var doc struct {
		Error struct {
			Kind string `json:"kind"`
		} `json:"error"`
	}
	if err := json.Unmarshal([]byte(lastLine(stderr)), &doc); err != nil {
		t.Fatalf("last stderr line is not the envelope: %v\n%s", err, stderr)
	}
	if doc.Error.Kind != "usage" {
		t.Fatalf("kind = %q", doc.Error.Kind)
	}

	_, textErr, textCode := runToktop(t, bin, "-o", "text", "--interval", "0")
	if textCode != exitUsage {
		t.Fatalf("-o text exit = %d, want %d\n%s", textCode, exitUsage, textErr)
	}
	if strings.HasPrefix(strings.TrimSpace(lastLine(textErr)), "{") {
		t.Fatalf("-o text usage error is JSON:\n%s", textErr)
	}
	if !strings.Contains(textErr, "--interval") {
		t.Fatalf("-o text stderr = %q, want the flag named", textErr)
	}
}

func TestSubcommandJSONEnvelope(t *testing.T) {
	bin := buildToktop(t)
	for _, args := range [][]string{
		{"-o", "json", "update", "--bogus"},
		{"-o", "json", "update", "extra"},
		{"-o", "json", "completion", "bogus"},
		{"-o", "json", "completion"},
		{"-o", "json", "help", "bogus"},
		{"-o", "json", "version", "extra"},
	} {
		stdout, stderr, code := runToktop(t, bin, args...)
		if code != exitUsage {
			t.Fatalf("%v exit = %d, want %d\nstderr: %s", args, code, exitUsage, stderr)
		}
		if strings.TrimSpace(stdout) != "" {
			t.Fatalf("%v stdout = %q, want empty", args, stdout)
		}
		var doc struct {
			Error struct {
				Kind    string `json:"kind"`
				Message string `json:"message"`
			} `json:"error"`
		}
		if err := json.Unmarshal([]byte(lastLine(stderr)), &doc); err != nil {
			t.Fatalf("%v last stderr line is not the envelope: %v\n%s", args, err, stderr)
		}
		if doc.Error.Kind != "usage" || doc.Error.Message == "" {
			t.Fatalf("%v error = %+v", args, doc.Error)
		}
		if strings.Contains(stderr, "Usage:") {
			t.Fatalf("%v stderr carries a usage screen under the envelope:\n%s", args, stderr)
		}
	}
	_, stderr, code := runToktop(t, bin, "-o", "text", "update", "--bogus")
	if code != exitUsage || !strings.Contains(stderr, "--bogus") || !strings.Contains(stderr, "toktop update --help") {
		t.Fatalf("-o text update --bogus = %d, want 2 and one line naming the flag and the help screen; stderr: %s", code, stderr)
	}
	if strings.Contains(stderr, "Usage:") {
		t.Fatalf("-o text update --bogus dumps the usage screen; stderr: %s", stderr)
	}
	if strings.HasPrefix(strings.TrimSpace(lastLine(stderr)), "{") {
		t.Fatalf("-o text update --bogus ends in JSON:\n%s", stderr)
	}
}

func TestSnapshotJSONAndText(t *testing.T) {
	bin := buildToktop(t)
	args := []string{"snapshot", "--demo", "--no-ingest", "--frames", "1", "--interval", "50ms"}
	stdout, stderr, code := runToktop(t, bin, append(args, "-o", "json")...)
	if code != 0 {
		t.Fatalf("snapshot -o json exit = %d\nstderr: %s", code, stderr)
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(stdout), &doc); err != nil {
		t.Fatalf("snapshot JSON: %v\n%s", err, stdout)
	}
	if _, wrapped := doc["items"]; wrapped {
		t.Fatalf("snapshot is wrapped in items: %s", stdout)
	}
	engines, _ := doc["engines"].([]any)
	if len(engines) == 0 {
		t.Fatalf("snapshot engines empty: %s", stdout)
	}
	if _, ok := doc["out_tok_per_s"]; !ok {
		t.Fatalf("snapshot missing out_tok_per_s: %s", stdout)
	}

	// auto when piped is JSON, the same document shape.
	autoOut, _, autoCode := runToktop(t, bin, args...)
	if autoCode != 0 {
		t.Fatalf("piped snapshot exit = %d", autoCode)
	}
	if !json.Valid([]byte(autoOut)) {
		t.Fatalf("piped snapshot is not JSON:\n%s", autoOut)
	}

	textOut, _, textCode := runToktop(t, bin, append(args, "-o", "text")...)
	if textCode != 0 {
		t.Fatalf("snapshot -o text exit = %d", textCode)
	}
	if json.Valid([]byte(textOut)) || !strings.Contains(strings.ToLower(textOut), "toktop") {
		t.Fatalf("-o text snapshot = %q, want the frame", textOut)
	}
}

// The CLI Spec snapshot fields must name every field the report emits, and
// name no field it does not: a field a client cannot see in the spec is
// invisible to codegen, and one declared but never written misleads.
// Optional (omitempty) fields may be absent from a given run, so the
// emitted check is the union over runs.
func TestSchemaSnapshotFieldsMatchReport(t *testing.T) {
	doc := newSchema("test")
	var snap *schemaCommand
	for i := range doc.Commands {
		if doc.Commands[i].Name == "snapshot" {
			snap = &doc.Commands[i]
			break
		}
	}
	if snap == nil {
		t.Fatal("schema declares no snapshot command")
	}
	declared := map[string]bool{}
	var collect func(prefix string, fields []schemaField)
	collect = func(prefix string, fields []schemaField) {
		for _, f := range fields {
			name := prefix + f.Name
			declared[name] = true
			if f.Items != nil && len(f.Items.Fields) > 0 {
				collect(name+"[].", f.Items.Fields)
			}
			if len(f.Fields) > 0 {
				collect(name+".", f.Fields)
			}
		}
	}
	collect("", snap.OutputFields)

	bin := buildToktop(t)
	emitted := map[string]bool{}
	var walk func(prefix string, v any)
	walk = func(prefix string, v any) {
		switch x := v.(type) {
		case map[string]any:
			for k, val := range x {
				emitted[prefix+k] = true
				switch val.(type) {
				case []any:
					walk(prefix+k+"[].", val)
				case map[string]any:
					walk(prefix+k+".", val)
				}
			}
		case []any:
			for _, e := range x {
				walk(prefix, e)
			}
		}
	}
	for _, extra := range [][]string{
		{"snapshot", "--demo", "--no-ingest", "--frames", "1", "--interval", "50ms", "-o", "json"},
		{"snapshot", "--no-ingest", "--frames", "1", "--interval", "50ms", "-o", "json"},
	} {
		stdout, _, code := runToktop(t, bin, extra...)
		if code != 0 {
			t.Fatalf("%v exit = %d", extra, code)
		}
		var report any
		if err := json.Unmarshal([]byte(stdout), &report); err != nil {
			t.Fatalf("snapshot JSON: %v\n%s", err, stdout)
		}
		walk("", report)
	}
	for name := range emitted {
		if !declared[name] {
			t.Errorf("report emits %q, which the CLI Spec snapshot does not declare", name)
		}
	}
	// Top-level fields are written on every report (lists as []), so each
	// must appear in at least one run, except the nullable omitempty ones
	// the spec marks as such. Nested omitempty fields are exempt.
	for _, f := range snap.OutputFields {
		if f.Nullable {
			continue
		}
		if !emitted[f.Name] {
			t.Errorf("CLI Spec declares %q, which the report never emits", f.Name)
		}
	}
}

// Nullable in the CLI Spec is the only absence signal a codegen client has:
// it means the key may be missing from a report. Every omitempty field in
// internal/ui/json.go's report structs therefore declares it, nested or not,
// and non-omitempty fields never do — a field present on every report must
// not generate an optional in a typed client. The sets below pin both halves
// against the json tags, so a new omitempty field cannot silently generate a
// required field, nor a required one an optional.
func TestSchemaNullableMatchesOmitEmptyFields(t *testing.T) {
	optional := map[string]bool{}
	for _, name := range []string{
		"demo", "demo_seed", "demo_origin", "system",
		"engines[].kind", "engines[].error", "engines[].version",
		"engines[].pid", "engines[].proc_rss_mib", "engines[].proc_cpu_pct",
		"engines[].kv_cache_pct", "engines[].ttft_ms",
		"engines[].models[].context_max",
		"agents[].id", "agents[].model", "agents[].kind",
		"agents[].thinking_tokens", "agents[].span_ms",
		"agents[].via_engine", "agents[].note",
		"agent_rates[].via_engine",
		"probes[].model", "probes[].error", "probes[].ttft_ms",
		"system.cpu_model", "system.os", "system.kernel",
		"system.drivers", "system.remote_host", "system.remote_error",
		"system.temps[].is_gpu",
		"system.gpus[].name", "system.gpus[].milli_c",
		"system.gpus[].power_w", "system.gpus[].driver",
	} {
		optional[name] = true
	}
	doc := newSchema("test")
	var snap *schemaCommand
	for i := range doc.Commands {
		if doc.Commands[i].Name == "snapshot" {
			snap = &doc.Commands[i]
			break
		}
	}
	if snap == nil {
		t.Fatal("schema declares no snapshot command")
	}
	declared := map[string]bool{}
	var collect func(prefix string, fields []schemaField)
	collect = func(prefix string, fields []schemaField) {
		for _, f := range fields {
			name := prefix + f.Name
			declared[name] = f.Nullable
			if f.Items != nil && len(f.Items.Fields) > 0 {
				collect(name+"[].", f.Items.Fields)
			}
			if len(f.Fields) > 0 {
				collect(name+".", f.Fields)
			}
		}
	}
	collect("", snap.OutputFields)
	for name, nullable := range declared {
		if nullable != optional[name] {
			t.Errorf("CLI Spec %q nullable=%v, want %v (omitempty in the report)", name, nullable, optional[name])
		}
	}
	for name := range optional {
		if _, ok := declared[name]; !ok {
			t.Errorf("CLI Spec declares no %q, but the report omits it when empty", name)
		}
	}
}

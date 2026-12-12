package main

import (
	"fmt"
	"io"
	"strings"

	"github.com/maci0/toktop/internal/core"
)

// The CLI Spec document. schema prints it and exits. It reads no config, no
// credentials, and no network: the document is this binary's own description.

func runSchema(out io.Writer, args []string, mode string) int {
	rest, ownMode, err := dropOutputFlagsMode(args)
	mode = mergeCallerMode(mode, ownMode)
	if err != nil {
		reportError(mode, "usage", err.Error(), "see 'toktop --help'")
		return exitUsage
	}
	rest, err = dropFalseBoolFlags(rest)
	if err != nil {
		reportError(mode, "usage", err.Error(), "see 'toktop --help'")
		return exitUsage
	}
	var termAt int
	rest, termAt = dropTerminator(rest)
	// Help and version are answered from the args that remain, not only
	// args[0]: 'schema --output=text --help' dropped its output flag and
	// read "--help" as a command name. A bare "help" word is not a help
	// flag here: it names the help command the spec itself lists, so
	// 'schema help' filters to that command like every sibling.
	if len(rest) > 0 && termAt != 0 && isHelpArg(rest[0]) {
		if len(rest) > 1 {
			return rejectExtraMode(mode, "toktop schema", rest[1])
		}
		return outputStatusMode(usage(out), mode)
	}
	if len(rest) > 0 && termAt != 0 && isVersionArg(rest[0]) {
		if len(rest) > 1 {
			return rejectExtraMode(mode, "toktop schema", rest[1])
		}
		return versionStatusMode(out, mode)
	}
	// An unknown flag beside --help/--version answers the screen, as at the
	// top level and in update/completion: the flag-shaped-word check below
	// only reads rest[0], so `schema --bogus --help` complained where every
	// sibling command printed the screen the reader asked for.
	if len(rest) > 0 && termAt != 0 {
		// Without a "--" terminator every word is flag-shaped input
		// (termAt is -1, and rest[:termAt] would panic), so the rescue
		// reads the whole remainder.
		flagArgs := rest
		if termAt > 0 {
			flagArgs = rest[:termAt]
		}
		switch explicitHelpArg(flagArgs, unknownFlagIn(flagArgs)) {
		case "help":
			return outputStatusMode(usage(out), mode)
		case "version":
			return versionStatusMode(out, mode)
		}
	}
	// A flag-shaped command word is an undefined flag, not a missing
	// command: 'schema --bogus' said no command "--bogus".
	if len(rest) > 0 && termAt != 0 && strings.HasPrefix(rest[0], "-") {
		bare, _, _ := strings.Cut(strings.TrimLeft(rest[0], "-"), "=")
		reportError(mode, "usage", "flag provided but not defined: "+flagToken(rest[0])+flagMisspellingHint(bare, []string{"help", "version", "output", "json"}), "see 'toktop --help'")
		return exitUsage
	}
	path := strings.Join(rest, " ")
	doc := newSchema(version)
	// An explicit empty word is a command name like any other: joining it
	// produced the empty path the no-argument branch below reads as "no
	// filter", so `schema ''` printed the whole document where `help ''`
	// and `schema ' '` are usage errors.
	if len(rest) > 0 {
		matched := filterCommands(doc.Commands, path)
		if len(matched) == 0 {
			hint := "run 'toktop schema' for the command list"
			if want, ok := wordSuggestion(path, []string{"snapshot", "dashboard", "schema", "version", "completion", "update", "help"}); ok {
				hint = fmt.Sprintf("did you mean 'toktop schema %s'? run 'toktop schema' for the command list", want)
			}
			reportError(mode, "usage", fmt.Sprintf("no command %q", path), hint)
			return exitUsage
		}
		doc.Commands = matched
	}
	return writeJSONDoc(out, doc)
}

func filterCommands(cmds []schemaCommand, path string) []schemaCommand {
	var out []schemaCommand
	prefix := path + " "
	for _, c := range cmds {
		if c.Name == path || strings.HasPrefix(c.Name, prefix) {
			out = append(out, c)
		}
	}
	return out
}

type schemaDoc struct {
	Clispec     string          `json:"clispec"`
	Name        string          `json:"name"`
	Version     string          `json:"version"`
	Description string          `json:"description"`
	Output      schemaOutput    `json:"output"`
	GlobalArgs  []schemaArg     `json:"global_args"`
	Commands    []schemaCommand `json:"commands"`
	Errors      []schemaError   `json:"errors"`
}

type schemaOutput struct {
	TTY   string `json:"tty"`
	Piped string `json:"piped"`
}

type schemaArg struct {
	Name        string   `json:"name"`
	Short       string   `json:"short,omitempty"`
	Type        string   `json:"type"`
	Enum        []string `json:"enum,omitempty"`
	Default     any      `json:"default,omitempty"`
	Description string   `json:"description,omitempty"`
	Required    bool     `json:"required,omitempty"`
}

type schemaCommand struct {
	Name         string        `json:"name"`
	Description  string        `json:"description"`
	Effects      string        `json:"effects"`
	OutputKind   string        `json:"output_kind,omitempty"`
	MediaType    string        `json:"media_type,omitempty"`
	Cardinality  string        `json:"cardinality,omitempty"`
	RequiresTTY  bool          `json:"requires_tty,omitempty"`
	Args         []schemaArg   `json:"args,omitempty"`
	OutputFields []schemaField `json:"output_fields,omitempty"`
	Errors       []string      `json:"errors,omitempty"`
}

type schemaField struct {
	Name        string          `json:"name"`
	Type        string          `json:"type"`
	Nullable    bool            `json:"nullable,omitempty"`
	Description string          `json:"description,omitempty"`
	Items       *schemaTypeNode `json:"items,omitempty"`
	Fields      []schemaField   `json:"fields,omitempty"`
}

type schemaTypeNode struct {
	Type     string          `json:"type"`
	Nullable bool            `json:"nullable,omitempty"`
	Items    *schemaTypeNode `json:"items,omitempty"`
	Fields   []schemaField   `json:"fields,omitempty"`
}

type schemaError struct {
	Kind        string `json:"kind"`
	ExitCode    int    `json:"exit_code"`
	Retryable   bool   `json:"retryable"`
	Description string `json:"description"`
}

func newSchema(ver string) schemaDoc {
	// Snapshot item shapes mirror internal/ui/jsonReport field for field:
	// a field the report emits but the spec does not declare is invisible
	// to a codegen client, and one declared but never emitted misleads.
	modelItems := &schemaTypeNode{
		Type: "object",
		Fields: []schemaField{
			{Name: "name", Type: "string"},
			{Name: "size_vram_bytes", Type: "integer"},
			{Name: "context_max", Type: "integer", Nullable: true},
		},
	}
	engineItems := &schemaTypeNode{
		Type: "object",
		Fields: []schemaField{
			{Name: "label", Type: "string"},
			{Name: "kind", Type: "string", Nullable: true},
			{Name: "addr", Type: "string"},
			{Name: "ok", Type: "boolean"},
			{Name: "error", Type: "string", Nullable: true},
			{Name: "version", Type: "string", Nullable: true},
			{Name: "pid", Type: "integer", Nullable: true},
			{Name: "proc_rss_mib", Type: "number", Nullable: true},
			{Name: "proc_cpu_pct", Type: "number", Nullable: true},
			{Name: "models", Type: "array", Items: modelItems},
			{Name: "out_tok_per_s", Type: "number"},
			{Name: "in_tok_per_s", Type: "number"},
			{Name: "running", Type: "integer"},
			{Name: "waiting", Type: "integer"},
			{Name: "kv_cache_pct", Type: "number", Nullable: true},
			{Name: "ttft_ms", Type: "number", Nullable: true},
		},
	}
	agentItems := &schemaTypeNode{
		Type: "object",
		Fields: []schemaField{
			{Name: "at", Type: "string"},
			{Name: "id", Type: "string", Nullable: true},
			{Name: "agent", Type: "string"},
			{Name: "model", Type: "string", Nullable: true},
			{Name: "kind", Type: "string", Nullable: true},
			{Name: "prompt_tokens", Type: "integer"},
			{Name: "output_tokens", Type: "integer"},
			{Name: "thinking_tokens", Type: "integer", Nullable: true},
			{Name: "span_ms", Type: "integer", Nullable: true},
			{Name: "via_engine", Type: "string", Nullable: true},
			{Name: "note", Type: "string", Nullable: true},
		},
	}
	probeItems := &schemaTypeNode{
		Type: "object",
		Fields: []schemaField{
			{Name: "at", Type: "string"},
			{Name: "addr", Type: "string"},
			{Name: "model", Type: "string", Nullable: true},
			{Name: "ok", Type: "boolean"},
			{Name: "error", Type: "string", Nullable: true},
			{Name: "ttft_ms", Type: "number", Nullable: true},
			{Name: "tok_per_s", Type: "number"},
			{Name: "tokens", Type: "integer"},
		},
	}
	rateItems := &schemaTypeNode{
		Type: "object",
		Fields: []schemaField{
			{Name: "agent", Type: "string"},
			{Name: "tok_per_s", Type: "number"},
			{Name: "prompt_per_s", Type: "number"},
			{Name: "tokens", Type: "integer"},
			{Name: "prompt_tokens", Type: "integer"},
			{Name: "thinking_tokens", Type: "integer"},
			{Name: "via_engine", Type: "string", Nullable: true},
			{Name: "last", Type: "string"},
		},
	}
	systemFields := []schemaField{
		{Name: "cpu_model", Type: "string", Nullable: true},
		{Name: "os", Type: "string", Nullable: true},
		{Name: "kernel", Type: "string", Nullable: true},
		{Name: "mem_total_mib", Type: "integer"},
		{Name: "mem_used_mib", Type: "integer"},
		{Name: "swap_total_mib", Type: "integer"},
		{Name: "swap_used_mib", Type: "integer"},
		{Name: "load1", Type: "number"},
		{Name: "load5", Type: "number"},
		{Name: "load15", Type: "number"},
		{Name: "host_uptime_secs", Type: "number"},
		{Name: "drivers", Type: "object", Nullable: true, Description: "Accelerator driver versions keyed by vendor."},
		{Name: "remote_host", Type: "string", Nullable: true},
		{Name: "remote_error", Type: "string", Nullable: true},
		{Name: "npus", Type: "array", Items: &schemaTypeNode{Type: "string"}},
		{Name: "temps", Type: "array", Items: &schemaTypeNode{
			Type: "object",
			Fields: []schemaField{
				{Name: "label", Type: "string"},
				{Name: "milli_c", Type: "integer"},
				{Name: "is_gpu", Type: "boolean", Nullable: true},
			},
		}},
		{Name: "gpus", Type: "array", Items: &schemaTypeNode{
			Type: "object",
			Fields: []schemaField{
				{Name: "vendor", Type: "string"},
				{Name: "index", Type: "integer"},
				{Name: "name", Type: "string", Nullable: true},
				{Name: "milli_c", Type: "integer", Nullable: true},
				{Name: "mem_used_mib", Type: "integer"},
				{Name: "mem_total_mib", Type: "integer"},
				{Name: "util_pct", Type: "number"},
				{Name: "power_w", Type: "number", Nullable: true},
				{Name: "driver", Type: "string", Nullable: true},
			},
		}},
	}
	return schemaDoc{
		Clispec:     "0.3",
		Name:        "toktop",
		Version:     ver,
		Description: "Dashboard for LLM inference engines and the agents calling them.",
		Output:      schemaOutput{TTY: "text", Piped: "json"},
		GlobalArgs: []schemaArg{
			{
				Name:        "--output",
				Short:       "-o",
				Type:        "string",
				Enum:        []string{"auto", "text", "json"},
				Default:     "auto",
				Description: "Output format. auto is text on a terminal and JSON otherwise. An explicit value always wins.",
			},
			{
				Name:        "--json",
				Type:        "boolean",
				Description: "Same as --output json.",
			},
			{Name: "--help", Short: "-h", Type: "boolean", Description: "Show help and exit."},
			{Name: "--version", Short: "-v", Type: "boolean", Description: "Print the version and exit."},
		},
		Commands: []schemaCommand{
			{
				Name:        "dashboard",
				Description: "Full-screen UI, the run with no subcommand. Needs a terminal. Without one it refuses with tty_required instead of painting control sequences or waiting.",
				Effects:     "read_only",
				OutputKind:  "opaque",
				MediaType:   "text/plain",
				RequiresTTY: true,
				Args:        snapshotArgs(),
				Errors:      []string{"usage", "tty_required", "failure", "interrupted"},
			},
			{
				Name:        "snapshot",
				Description: fmt.Sprintf("Print one snapshot of the readings the dashboard collects, then exit. Same run as --once. Text on a terminal, JSON when stdout is not a terminal, unless -o says otherwise. The JSON document is one object, not a list. A retry reads again and does not change the engines. The agents and probes collections are the retained tail of their live feeds, capped at %s events and %s samples respectively; a busier feed sheds its oldest entries rather than growing without bound, and the report does not say when that happened.", core.FormatInt(core.AgentHistoryLen), core.FormatInt(core.ProbeHistoryLen)),
				Effects:     "read_only",
				Cardinality: "single",
				Args:        snapshotArgs(),
				OutputFields: []schemaField{
					{Name: "schema", Type: "integer", Description: "Report shape revision. Not the CLI Spec version."},
					{Name: "version", Type: "string"},
					{Name: "demo", Type: "boolean", Nullable: true},
					{Name: "demo_seed", Type: "integer", Nullable: true},
					{Name: "demo_origin", Type: "string", Nullable: true, Description: "Present on every demo report: the pinned --origin, or the instant an unpinned run started at."},
					{Name: "at", Type: "string"},
					{Name: "uptime_secs", Type: "number"},
					{Name: "engines_up", Type: "integer"},
					{Name: "engines", Type: "array", Items: engineItems},
					{Name: "out_tok_per_s", Type: "number"},
					{Name: "in_tok_per_s", Type: "number"},
					{Name: "agents", Type: "array", Items: agentItems},
					{Name: "probes", Type: "array", Items: probeItems},
					{Name: "system", Type: "object", Nullable: true, Fields: systemFields},
					{Name: "agent_rates", Type: "array", Items: rateItems},
				},
				Errors: []string{"usage", "failure", "interrupted"},
			},
			{
				Name:         "schema",
				Description:  "Print this CLI Spec document as one JSON object and exit. Ignores the output flag on success: the document is JSON in every mode. Needs no config, credentials, or network.",
				Effects:      "read_only",
				Cardinality:  "single",
				Args:         []schemaArg{{Name: "command", Type: "string", Description: "Optional command name to filter the document to."}},
				OutputFields: schemaSelfFields(),
				Errors:       []string{"usage"},
			},
			{
				Name:        "version",
				Description: "Print the version line. The line is the artifact; -o does not reencode it.",
				Effects:     "read_only",
				OutputKind:  "opaque",
				MediaType:   "text/plain",
				Errors:      []string{"usage"},
			},
			{
				Name:        "help",
				Description: "Print the help screen. The screen is the artifact; -o does not reencode it.",
				Effects:     "read_only",
				OutputKind:  "opaque",
				MediaType:   "text/plain",
				Args:        []schemaArg{{Name: "topic", Type: "string", Description: "update, version, completion, schema, snapshot, dashboard, or help"}},
				Errors:      []string{"usage"},
			},
			{
				Name:        "completion",
				Description: "Print a shell completion script. The script is the artifact; -o does not reencode it.",
				Effects:     "read_only",
				OutputKind:  "opaque",
				MediaType:   "text/plain",
				Args:        []schemaArg{{Name: "shell", Type: "string", Required: true, Enum: []string{"bash", "zsh", "fish"}}},
				Errors:      []string{"usage"},
			},
			{
				Name:        "update",
				Description: "Install the latest release, or with --check print its URL and install nothing. Repeating a run that is already current exits 0 and changes nothing. A failed download can be retried; there is no separate idempotency key because the requested state is the current release.",
				Effects:     "idempotent",
				OutputKind:  "opaque",
				MediaType:   "text/plain",
				Args: []schemaArg{
					{Name: "--check", Type: "boolean", Description: "Print the release URL and install nothing."},
					{Name: "--repo", Type: "string", Description: "GitHub repository owner/name.", Default: "maci0/toktop"},
				},
				Errors: []string{"usage", "failure", "interrupted"},
			},
		},
		Errors: []schemaError{
			{Kind: "usage", ExitCode: exitUsage, Retryable: false, Description: "The invocation was wrong. Nothing was attempted."},
			{Kind: "failure", ExitCode: exitFailure, Retryable: true, Description: "The run could not collect a snapshot or write its result."},
			{Kind: "tty_required", ExitCode: exitTTYRequired, Retryable: false, Description: "The full-screen UI needs a terminal and stdout is not one."},
			{Kind: "interrupted", ExitCode: 130, Retryable: true, Description: "SIGINT or SIGTERM stopped the run."},
		},
	}
}

func schemaSelfFields() []schemaField {
	return []schemaField{
		{Name: "clispec", Type: "string"},
		{Name: "name", Type: "string"},
		{Name: "version", Type: "string"},
		{Name: "description", Type: "string"},
		{Name: "output", Type: "object"},
		{Name: "global_args", Type: "array", Items: &schemaTypeNode{Type: "object"}},
		{Name: "commands", Type: "array", Items: &schemaTypeNode{Type: "object"}},
		{Name: "errors", Type: "array", Items: &schemaTypeNode{Type: "object"}},
	}
}

func snapshotArgs() []schemaArg {
	return []schemaArg{
		{Name: "--ingest", Type: "string", Description: "Agent-event endpoint address."},
		{Name: "--no-hot-reload", Type: "boolean", Description: "Do not restart when the binary changes. Dashboard only."},
		{Name: "--opencode-db", Type: "boolean", Description: "With --agents: read opencode's SQLite session database (needs a build with -tags sqlite; --opencode-db=false skips it)."},
		{Name: "--demo", Type: "boolean", Description: "Simulated fleet, no engines and no network."},
		{Name: "--once", Type: "boolean", Description: "Same run as the snapshot command."},
		{Name: "--plain", Type: "boolean", Description: "Linear text report. Ignored when the snapshot is JSON."},
		{Name: "--frames", Type: "integer", Description: "Snapshots to wait for before printing. JSON and plain print the last one."},
		{Name: "--interval", Type: "duration", Description: "Poll interval."},
		{Name: "--add", Type: "url", Description: "OpenAI-compatible endpoint. Repeatable."},
		{Name: "--agents", Type: "boolean"},
		{Name: "--no-ingest", Type: "boolean"},
		{Name: "--probe", Type: "integer"},
		{Name: "--no-color", Type: "boolean", Description: "Strip terminal styling (same as NO_COLOR=1)."},
		{Name: "--seed", Type: "integer"},
		{Name: "--origin", Type: "string"},
		{Name: "--ssh-key", Type: "path"},
		{Name: "--bearer", Type: "string", Description: "Bearer token for --add. Prefer TOKTOP_BEARER or OMNIROUTE_API_KEY."},
		{Name: "target", Type: "string", Description: "ssh://[user@]host[:port], repeatable. No password in the URL."},
	}
}

package procs

import (
	"slices"
	"testing"
)

func TestParseDarwinProcessesKeepsUnicodeSpacesInArgv(t *testing.T) {
	// ps joins argv with ASCII space; an executable path may legally carry
	// a Unicode space (U+00A0, U+3000). strings.Fields splits there and
	// argv[0] becomes a fragment no engine matcher reads.
	for _, nbsp := range []string{"\u00a0", "\u3000", "\u2003"} {
		line := "123 2.5 4096 /opt/My" + nbsp + "Agents/ollama serve --port 11434\n"
		list := parseDarwinProcesses(line)
		if len(list) != 1 {
			t.Fatalf("U+%04X: processes = %+v, want one process", []rune(nbsp)[0], list)
		}
		p := list[0]
		if want := "/opt/My" + nbsp + "Agents/ollama"; p.name != want || p.args[0] != want {
			t.Errorf("U+%04X: name/argv0 = %q/%q, want %q whole", []rune(nbsp)[0], p.name, p.args[0], want)
		}
		if port := ExtractPort(p.args); port != 11434 {
			t.Errorf("U+%04X: port = %d, want 11434", []rune(nbsp)[0], port)
		}
		if p.engine != "ollama" {
			t.Errorf("U+%04X: engine = %q, want ollama", []rune(nbsp)[0], p.engine)
		}
	}
}

func TestParseDarwinProcesses(t *testing.T) {
	for _, line := range []string{
		"123 2.5 4096 /usr/bin/ollama serve --port 11434",
		"  123   2.5  4096 /usr/bin/ollama   serve --port 11434  ",
		"\t123\t2.5\t4096\t/usr/bin/ollama\tserve\t--port\t11434",
	} {
		t.Run(line, func(t *testing.T) {
			list := parseDarwinProcesses("\ninvalid\n" + line + "\n")
			if len(list) != 1 {
				t.Fatalf("processes = %+v, want one process", list)
			}
			p := list[0]
			if p.pid != 123 || p.cpuPercent != 2.5 || p.rss != 4096*1024 || p.name != "/usr/bin/ollama" {
				t.Errorf("process = %+v, want pid 123, CPU 2.5, RSS 4194304 and ollama executable", p)
			}
			if want := []string{"/usr/bin/ollama", "serve", "--port", "11434"}; !slices.Equal(p.args, want) {
				t.Errorf("args = %q, want %q", p.args, want)
			}
			if port := ExtractPort(p.args); port != 11434 {
				t.Errorf("port = %d, want 11434", port)
			}
		})
	}
}

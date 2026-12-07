//go:build windows

package selfreload

import (
	"fmt"
	"os"
)

// Restart cannot swap the process image on Windows the way exec(2) allows,
// so it reports the manual step instead and lets the caller exit normally.
func Restart(string, []string, []string) {
	fmt.Fprintln(os.Stderr, "toktop: hot-reload unsupported on windows; restart toktop")
	// The terminal is restored and the process exits normally after this,
	// so the audit log is the record that outlives the run: without the
	// line, the log holds a "binary changed, restarting" and then a fresh
	// config line with nothing saying the restart itself was refused.
	audit().Warn("toktop: hot reload unsupported on this platform; restart toktop manually")
}

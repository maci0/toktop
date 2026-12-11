//go:build !windows

package selfreload

import (
	"fmt"
	"os"
	"syscall"

	"github.com/maci0/toktop/internal/core"
	"github.com/maci0/toktop/internal/logcfg"
)

// Restart replaces the current process with a fresh copy of itself, keeping
// arguments and environment. The terminal is restored by the caller before
// this is attempted. Either the process image is replaced, so this call
// never returns, or the reason is reported and toktop exits nonzero.
//
// The reason names the binary it could not exec, and that path is under the
// account's home on an asdf, a rustup or a `go install` prefix. The line is
// the last thing a failing reload prints and the first thing a bug report
// carries, so the home folds to "~" as it does everywhere else toktop
// reports a path.
func Restart(selfPath string, argv, env []string) {
	if err := syscall.Exec(selfPath, argv, env); err != nil {
		fmt.Fprintf(os.Stderr, "toktop: %s\n", core.SanitizeText(core.RedactHome(err.Error())))
		// The exec failed, so this process is about to exit with the
		// terminal restored and the audit log as the record that
		// outlives the frame: without this line the log holds a
		// "binary changed, restarting" with no end to it.
		audit().Error("toktop: hot reload restart failed",
			"path", logcfg.Field(core.RedactHome(selfPath), logcfg.FieldCap),
			"error", logcfg.RedactedField(err.Error(), logcfg.FieldCap))
		os.Exit(1)
	}
}

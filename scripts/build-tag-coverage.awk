# Reports whether a Go file's positive //go:build constraints are covered
# by tags some gate sets. Usage:
#   awk -v known=" tag1 tag2 ... " -f scripts/build-tag-coverage.awk file.go
# Exit 0: the file has a positive identifier no gate-removable tag covers
# (an unknown-only constraint: orphan). Exit 1: every positive identifier is
# known (or the file has no positive identifier). Exit handled by the caller;
# a syntax/IO failure exits non-zero from awk itself, which the caller treats
# as a refusal rather than a pass.
#
# A constraint is covered when ANY positive identifier in it is known: a
# `windows || neverbuilt` file still builds on the windows leg, and a
# `linux && neverbuilt` file builds nowhere in practice but is covered by a
# known positive tag, so it is not flagged here (the conjunction with an
# unknown tag is the rarer shape and a human reads it faster than a gate
# could prove it). Negated identifiers never make a file an orphan: every
# normal build satisfies `!neverbuilt`.
function flush(    ) {
	if (id == "") return
	if (!neg) {
		if (index(known, " " id " ") > 0 || id ~ /^go1[.]/ ||
		    id ~ /^goexperiment[.]/)
			covered = 1
		else
			unknown = 1
	}
	id = ""
}
function reset(    ) {
	neg = 0
	id = ""
}
/^[ \t]*\/\/go:build[ \t]/ {
	line = $0
	sub(/^[ \t]*\/\/go:build[ \t]*/, "", line)
	for (i = 1; i <= length(line); i++) {
		c = substr(line, i, 1)
		if (c ~ /[A-Za-z0-9_.]/) {
			id = id c
			continue
		}
		flush()
		neg = (c == "!")
	}
	flush()
}
END {
	if (unknown && !covered) exit 0
	exit 1
}

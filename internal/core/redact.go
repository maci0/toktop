package core

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

// lookupFoldsCase reports whether this platform's file systems match a path
// name case-insensitively, which is what lets two spellings of one directory
// stand in for each other when a home is compared against a path. Linux stores
// UTF-8 exactly and a Windows volume holds UTF-16 where the composed and
// decomposed spellings of a name are different names, so only the two case-folding
// platforms answer true. RedactHome and ShortDir's stripHome both decide this
// way and have to agree: a home they disagree about is one a note keeps the
// account name of.
func lookupFoldsCase() bool { return runtime.GOOS == "windows" || runtime.GOOS == "darwin" }

// RedactHome rewrites the home directory in msg to "~". An absolute path
// under $HOME names the account that owns it, and toktop's diagnostics are
// copied into issues and bug reports; the path is what makes them
// unpostable, not the file name alone.
//
// The rewrite folds case and Unicode normalization on the platforms whose
// file systems look names up that way: there the same directory reaches the
// message spelled the way the process that named it wrote it, which is not
// always how UserHomeDir spells it ("C:\Users\me" against "c:\users\me", a
// macOS home stored decomposed against the composed spelling in argv).
// Everywhere else two spellings really are two directories, so folding one
// into the other would hide the path that matters.
func RedactHome(msg string) string {
	home, err := os.UserHomeDir()
	if err != nil || !filepath.IsAbs(home) {
		return msg
	}
	home = filepath.Clean(home)
	if filepath.Dir(home) == home {
		return msg // a filesystem root would swallow every absolute path
	}
	folded := lookupFoldsCase()
	// Windows names one directory with either separator, and a path reaching
	// a message can carry either: a user-supplied argument, an ssh target, or
	// a tool built for another platform all spell it with '/'. Matching only
	// the platform separator leaves the account name in the message, so the
	// other spelling is folded too. Either spelling may be followed by either
	// separator ("C:\Users\me/.config", the shape home+"/..." builds), so
	// both are tried after each. On the platforms that have one separator
	// this is the home itself, followed by that separator.
	spellings := []string{home}
	seps := []string{string(filepath.Separator)}
	if slash := filepath.ToSlash(home); slash != home {
		spellings = append(spellings, slash)
		seps = append(seps, "/")
	}
	bare := make([]string, 0, len(spellings))
	for _, spelling := range spellings {
		for _, sep := range seps {
			from, to := spelling+sep, "~"+sep
			if folded {
				// The file systems behind the folding platforms also look
				// names up normalization-insensitively, so the comparison has
				// to be made there too: a home directory macOS stored
				// decomposed ("réne" as "e" plus U+0301) is the same account as
				// the composed spelling a process carries, and comparing bytes
				// leaves the account name in the message.
				msg, from = normalizeSpelling(msg), normalizeSpelling(from)
				msg = replaceFold(msg, from, to)
			} else {
				msg = strings.ReplaceAll(msg, from, to)
			}
		}
		bare = append(bare, normalizeSpelling(spelling))
	}
	// A message that is exactly the home directory carries the same account
	// name as a path under it, and the separator-terminated match above leaves
	// it untouched. A longer message ending in the home path is not rewritten.
	// The comparison folds too: the path above does, so on those platforms
	// the same directory spelled in another case is still the home directory.
	for _, spell := range bare {
		if msg == spell || (folded && strings.EqualFold(msg, spell)) {
			return "~"
		}
	}
	return msg
}

// userHomePrefixes are the directories a home sits under on the systems a
// remote login can land on. Which one applies is not knowable from here, so
// each is tried: a path that does not exist on the peer costs nothing.
// The enterprise layouts are here for the same reason as the desktop ones:
// RHEL and Fedora Silverblue put a home under /var/home, SUSE under
// /export/home, and an HPC or NAS peer commonly mounts one under /nfs/home
// or /srv/homes. A peer that spells its home under one of those leaves the
// account in the text this exists to remove.
var userHomePrefixes = []string{
	"/home/", "/Users/", `\Users\`,
	"/var/home/", "/export/home/", "/nfs/home/", "/srv/homes/",
}

// RedactUserHome rewrites the home directory of the named account in msg to
// "~". RedactHome only folds the home of the account toktop runs as, and the
// text a remote host produces names the peer's account instead: a failing
// vitals script reports "/home/<user>/.bashrc: No such file" from the far
// side, and that line is quoted into the frame, into the --json report and
// into the audit log, all of which outlive the run and get pasted into
// issues.
//
// Case and Unicode normalization are folded whatever the local platform does
// with names, because the peer's platform is not the local one: the account
// being hidden is the same account spelled a case away, and a fold that
// missed it would leave the name in the text it exists to remove. The
// normalization here is always NFC, not the platform spelling fold
// normalizeSpelling: that fold is the identity off macOS, where byte-equal
// paths are different files, but the peer who wrote msg is not this host.
// On Linux a peer's "/home/café" spelled decomposed (e + U+0301, the form a
// macOS peer's filesystem returns) beside the composed account the caller
// read from its ssh target survived every prefix fold and reached the log
// whole. Composing the scan changes only the bytes of a message that names
// the account, and a message naming no such home comes back composed:
// composing is the identity on already-composed text, which is what every
// producer here writes.
func RedactUserHome(user, msg string) string {
	// A user is one path component. A name carrying a separator or a volume
	// would fold text the account never named, and the empty name is not an
	// account at all.
	if user == "" || msg == "" || user == "." || user == ".." {
		return msg
	}
	if strings.ContainsAny(user, `/\:`) {
		return msg
	}
	spelled := norm.NFC.String(user)
	scan := norm.NFC.String(msg)
	for _, prefix := range userHomePrefixes {
		scan = foldUserHomePrefix(scan, prefix+spelled)
	}
	return scan
}

// RedactAnyUserHome rewrites every home directory in msg to "~", whichever
// account owns it. RedactHome folds the account toktop runs as and
// RedactUserHome folds one account the caller already knows the name of, and
// neither reaches the text here: a field a client posts carries the account
// the client runs as, which is this one only when the client is this process.
// That text reaches the feed, the live dashboard and the --json report, which
// are redirected into files and pasted into issues, with the account name in
// whichever field the sender chose.
//
// The account is read off the path rather than supplied, so a home the local
// account's is not a prefix of still folds. Case and Unicode normalization
// fold for the same reason RedactUserHome folds them: the platform the path
// was written on is not knowable from here. The normalization is always
// NFC, not the platform spelling fold, for the same reason RedactUserHome
// states: off macOS the identity fold left a decomposed account in the
// message whole. The account is read out of the composed scan, so its
// length and boundary are measured in the form the fold writes, and a
// message naming no home comes back composed, which changes nothing a
// composed producer wrote.
//
// The prefixes overlap, /home/ being the tail of /export/home/ and
// /nfs/home/, and folding one of them leaves a "~" with the rest of the path
// behind it for a later prefix to match. The list is walked until a pass folds
// nothing, so a home nested inside another is folded too and the message
// reads the same whether it is redacted once or twice: "/export/home/a/home/b"
// is "~~", not "~/home/b" from the first call and "~~" from the second. A
// caller that renders a field and then stores it, as the ingest path does,
// would otherwise show an account the input named and a report that was
// scrubbed once.
func RedactAnyUserHome(msg string) string {
	if msg == "" {
		return msg
	}
	scan := norm.NFC.String(msg)
	// Every pass that changes scan shrinks it: a fold replaces a prefix and
	// its account name (at least the prefix plus one name byte) with one
	// "~", so a changing pass is shorter by at least one byte and passes
	// cannot exceed len(scan). The bound states that termination argument
	// in code instead of leaving an open loop to run on untrusted text if
	// a future fold ever grew the text: past it, whatever prefixes remain
	// stay unfolded rather than looping forever.
	for range len(scan) + 1 {
		pass := scan
		for _, prefix := range userHomePrefixes {
			pass = foldAnyHomePrefix(pass, prefix)
		}
		if pass == scan {
			return scan
		}
		scan = pass
	}
	return scan
}

// maxAccountNameLen is the longest name read as an account, counted in
// characters and not in bytes. POSIX caps a login name at 32 characters and
// no system toktop runs on exceeds a hundred, so a longer run is a file name
// in a directory that happens to be spelled "home", and folding it would
// replace a readable path with a bare "~".
//
// The cap is in characters because the thing it bounds is a name a person
// reads. Counted in bytes it reached a third of the way through a
// non-Latin name: a 34-character Japanese account name is 102 bytes, so
// /home/<name>/proj was read as a file called <name> in a directory called
// "home" and copied through, account name and all, by every fold in this
// file. The loop below already counts one rune at a time, so the unit is the
// only thing that had to change.
const maxAccountNameLen = 100

// foldAnyHomePrefix rewrites every home in msg that one prefix introduces to
// "~", the account being the single component that follows the prefix. The
// prefix alone does not fold: what follows it decides whether the text names
// an account (a name, folded) or a file in a directory that happens to be
// spelled "home" (no name, or a hidden one, copied through).
func foldAnyHomePrefix(msg, prefix string) string {
	// A prefix that appears nowhere is the common case for all but one of
	// the seven, and a builder built up front copied the whole message to
	// say so: RedactAnyUserHome allocated and copied a full string per
	// prefix per pass for text that named no home at all, and the ingest
	// path runs it over every field of every posted event. The builder is
	// therefore created once the prefix is known to be there, and a miss
	// returns the caller's own string.
	at, n, ok := indexFold(msg, prefix)
	if !ok {
		return msg
	}
	var b strings.Builder
	for ok {
		name, boundary := "", false
		if homeNameStartsAt(msg, at) {
			name, boundary = accountName(msg[at+n:])
		}
		if !boundary {
			// Not a home: "x/home/me" is a file called "me" in a directory
			// called "x", and "/home/README" is a file. Copy the matched
			// bytes rather than the pattern, which folds to them, and resume
			// after them so the same text is not matched again.
			b.WriteString(msg[:at+n])
			msg = msg[at+n:]
		} else {
			b.WriteString(msg[:volumeStart(msg, at)])
			b.WriteByte('~')
			msg = msg[at+n+len(name):]
		}
		at, n, ok = indexFold(msg, prefix)
	}
	b.WriteString(msg)
	return b.String()
}

// homeNameStartsAt reports whether the text before the matched prefix ends it,
// so a prefix is read as a directory boundary only where a path or a sentence
// puts one. A letter, digit, dot, dash or underscore ahead of it means the
// prefix is the tail of a longer name.
func homeNameStartsAt(msg string, at int) bool {
	if at == 0 {
		return true
	}
	r, _ := utf8.DecodeLastRuneInString(msg[:at])
	return !(r == '.' || r == '-' || r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r))
}

// accountName returns the one path component msg begins with, when it is
// spelled like a login name, and whether there was one. A name carrying a
// separator is a prefix's worth of text this cannot judge; a name starting
// with a dot is a hidden directory, which no account is; a name with a space
// or any other character outside the set a login name is built from is a file.
//
// A file sitting directly in such a directory is spelled like a login name and
// folds with it: "/home/README.md" and "/home/asmith" are the same text to a
// reader that cannot see the file system, and the account is the one that must
// not survive.
func accountName(msg string) (name string, ok bool) {
	end, chars := 0, 0
	for end < len(msg) {
		r, w := utf8.DecodeRuneInString(msg[end:])
		if r == '/' || r == '\\' {
			break
		}
		if r != '.' && r != '-' && r != '_' && !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			return "", false
		}
		end += w
		if chars++; chars > maxAccountNameLen {
			break
		}
	}
	name = msg[:end]
	if name == "" || name[0] == '.' || chars > maxAccountNameLen {
		return "", false
	}
	return name, true
}

// foldUserHomePrefix rewrites every occurrence of home in msg that the
// account ends, leaving the ones it only starts: "/home/me" hides
// "/home/mem" and "/home/me-too", which are other accounts.
func foldUserHomePrefix(msg, home string) string {
	var b strings.Builder
	for {
		at, n, ok := indexFold(msg, home)
		if !ok {
			b.WriteString(msg)
			return b.String()
		}
		if nameContinues(msg[at+n:]) {
			// Another account's name begins here. Copy the matched bytes
			// rather than the pattern, which folds to them and need not be
			// spelled the same way, and resume after them so the search does
			// not stall on the same prefix. Everything up to the match is
			// copied whole: the drive letter is only pulled along when the
			// "~" below replaces the match, and writing msg[:at] here is what
			// keeps "C:\Users\me-too" from losing its "C:" to a match that
			// is going to be copied back verbatim anyway.
			b.WriteString(msg[:at])
			b.WriteString(msg[at : at+n])
			msg = msg[at+n:]
			continue
		}
		b.WriteString(msg[:volumeStart(msg, at)])
		b.WriteByte('~')
		msg = msg[at+n:]
	}
}

// volumeStart returns where the drive letter of a Windows path beginning at
// at starts, or at itself when there is none. A home under the drive reads
// "C:\Users\me", and leaving the volume behind would fold it to "C:~", which
// names a directory rather than the account that owns it.
func volumeStart(msg string, at int) int {
	if at >= 2 && msg[at-1] == ':' && isDriveLetter(msg[at-2]) {
		return at - 2
	}
	return at
}

func isDriveLetter(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

// nameContinues reports whether the text after a matched account name extends
// it into a different name. A path separator or the end of the text end the
// name, and so does a drive letter: "\Users\meC:\Users\me" names the home
// twice, and reading that "C" as the start of a longer account name leaves the
// first mention in the text this exists to remove. Letters, digits and the
// separators a shell or a file system puts inside one do not.
func nameContinues(rest string) bool {
	if rest == "" {
		return false
	}
	r, _ := utf8.DecodeRuneInString(rest)
	if r == '/' || r == '\\' {
		return false
	}
	if r < utf8.RuneSelf && isDriveLetter(byte(r)) && len(rest) > 1 && rest[1] == ':' {
		return false
	}
	return r == '.' || r == '-' || r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r)
}

// ReplaceFold replaces every case-insensitive occurrence of old in s with
// new. It is replaceFold for a caller outside this package that has to fold a
// name out of text it did not receive as a path: a store directory spells a
// working directory with its separators turned into '-', so the account
// inside it is not a path element any prefix fold can see, and a byte-exact
// strings.ReplaceAll leaves it in the line the operator pastes into an issue
// whenever the store wrote the spelling the process carried and the
// environment spells the account the other way ("users-dev" against
// "Users-Dev").
//
// It folds case only, so the caller composes both sides to one normalization
// form first; replaceFold compares runes and cannot see a composed and a
// decomposed spelling of one name as equal.
func ReplaceFold(s, old, new string) string { return replaceFold(s, old, new) }

// replaceFold replaces every case-insensitive occurrence of old with new,
// leaving the matched text's own spelling to the caller. Runes are compared
// one at a time because a folded rune is not always as wide as the one it
// folds from, so searching lowercased copies of the two strings would land on
// the wrong offset. The resume offset is the match's own length for the same
// reason: advancing by len(old) skips past the text the match actually spanned.
func replaceFold(s, old, new string) string {
	var b strings.Builder
	for {
		at, n, ok := indexFold(s, old)
		if !ok {
			b.WriteString(s)
			return b.String()
		}
		b.WriteString(s[:at])
		b.WriteString(new)
		s = s[at+n:]
	}
}

// indexFold returns where the first case-insensitive occurrence of sub begins
// in s and how many bytes it spans there, and whether it found one. The span
// is the one the occurrence occupies in s, which is not len(sub): the two
// spellings fold together but need not be the same width in bytes (U+212A
// KELVIN SIGN against "k"). Resuming by len(sub) would step past the text the
// match covered, splitting the wide rune or running off the end of s.
//
// The first rune of sub is resolved once and every offset of s is tested
// against it before the rest of the pattern is walked. Without that, a
// caller searching for one of userHomePrefixes paid a decode, a SimpleFold
// orbit walk and a byte compare for the prefix's first rune at every offset
// of s, per prefix, per pass: seven prefixes times every character is what
// RedactAnyUserHome spent on a short note, and it runs on the unauthenticated
// ingest path for every field of every posted event. The prefilter is exact,
// not a heuristic: a rune folds to sub[0] exactly when the first rune
// comparison would have succeeded, so a skip is a comparison the walk
// already made and lost.
//
// An ASCII byte on both sides is an ASCII case pair and is settled by one
// byte compare, without the orbit walk that answered a third of the profile.
// A wide rune on either side takes the orbit walk, because that is where the
// pattern lives: U+212A KELVIN SIGN folds onto "k" and U+0130 DOTTED_I does
// not fold onto "i", and TestReplaceFold pins both directions, a wide
// pattern against ASCII text included. Each branch advances by the width the
// walk just measured, so no offset ever lands inside a multi-byte rune.
func indexFold(s, sub string) (at, n int, ok bool) {
	if sub == "" {
		return 0, 0, false
	}
	first, _ := utf8.DecodeRuneInString(sub)
	ascii := sub[0] < utf8.RuneSelf
	low := asciiLower(sub[0])
	for i := 0; i < len(s); {
		var hit bool
		w := 1
		if b := s[i]; b < utf8.RuneSelf && ascii {
			hit = asciiLower(b) == low
		} else {
			got, n := utf8.DecodeRuneInString(s[i:])
			w = n
			hit = equalFoldRune(got, first)
		}
		if hit {
			if n := prefixFoldLen(s[i:], sub); n > 0 {
				return i, n, true
			}
		}
		i += w
	}
	return 0, 0, false
}

// asciiLower is the ASCII half of core.FoldASCII, on one byte.
func asciiLower(c byte) byte {
	if c >= 'A' && c <= 'Z' {
		return c + ('a' - 'A')
	}
	return c
}

// prefixFoldLen returns the byte length of the case-insensitive match for
// prefix at the start of s, or 0 when s does not begin with it. A match
// always spans at least one byte, so 0 is unambiguous.
func prefixFoldLen(s, prefix string) int {
	i := 0
	for _, want := range prefix {
		if i == len(s) {
			return 0
		}
		got, w := utf8.DecodeRuneInString(s[i:])
		if !equalFoldRune(got, want) {
			return 0
		}
		i += w
	}
	return i
}

// equalFoldRune reports whether a and b are the same letter under simple case
// folding, the rule strings.EqualFold applies and the one the file systems
// behind the platforms that fold case use to match names. unicode.ToLower is
// a different mapping and disagrees with EqualFold on exactly the runes that
// matter here: ToLower leaves U+017F alone and turns "S" into "s", so a home
// spelled with a long s survives the prefix rewrite while RedactHome's own
// bare-home comparison, which calls EqualFold, recognizes it.
func equalFoldRune(a, b rune) bool {
	if a == b {
		return true
	}
	for f := unicode.SimpleFold(a); f != a; f = unicode.SimpleFold(f) {
		if f == b {
			return true
		}
	}
	return false
}

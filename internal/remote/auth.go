package remote

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/maci0/toktop/internal/core"
	"github.com/maci0/toktop/internal/logcfg"
	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"
	"golang.org/x/term"
)

// defaultKeyPaths lists the per-user private keys tried after any explicitly
// configured one, approximating ssh's default identities. A home that is
// unset or not absolute names no path, the rule homeDir states for
// ~/.ssh/config.
func defaultKeyPaths() []string {
	home := homeDir()
	if home == "" {
		return nil
	}
	names := []string{"id_ed25519", "id_ecdsa", "id_rsa"}
	paths := make([]string, 0, len(names))
	for _, n := range names {
		paths = append(paths, filepath.Join(home, ".ssh", n))
	}
	return paths
}

// maxPrivateKeyBytes bounds one private-key read. A real key is under
// a kilobyte; without the cap a padded key file is read whole into
// memory on every connect and reconnect.
const maxPrivateKeyBytes = 1 << 20

// loadSigner reads one private key file. An encrypted key yields a named
// error rather than a prompt, so a headless run never blocks; whether that
// error aborts the auth chain or just drops the key is keyFileAuth's call.
func loadSigner(path string) (ssh.Signer, error) {
	// The mode check rides the same open as the read, so the file checked
	// is the file parsed. A regular file only: a directory or device at a
	// key path is not a key.
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	fi, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, err
	}
	if !fi.Mode().IsRegular() {
		f.Close()
		return nil, fmt.Errorf("%s: not a regular file", filepath.Base(path))
	}
	if err := privateKeyMode(path, fi); err != nil {
		f.Close()
		return nil, err
	}
	b, err := io.ReadAll(io.LimitReader(f, maxPrivateKeyBytes+1))
	// A Close on a network or FUSE mount is where a delayed read error
	// surfaces; parsing possibly truncated bytes would present a partial
	// key as a malformed one, so a close failure is a failed read, the
	// way fileChecksum and the rooted readers rule.
	if cerr := f.Close(); cerr != nil && err == nil {
		err = cerr
	}
	if err != nil {
		return nil, err
	}
	if len(b) > maxPrivateKeyBytes {
		return nil, fmt.Errorf("%s: over %d bytes; refusing a private key that large", filepath.Base(path), maxPrivateKeyBytes)
	}
	s, err := ssh.ParsePrivateKey(b)
	if _, ok := errors.AsType[*ssh.PassphraseMissingError](err); ok {
		return nil, fmt.Errorf("%s: encrypted; use a passphrase-less key or ssh-agent", filepath.Base(path))
	}
	return s, err
}

// keyFileAuth builds an AuthMethod from one key file. required marks the
// target's own key (--ssh-key, or IdentityFile from ~/.ssh/config): its load
// failure must reach the operator instead of degrading into a confusing
// generic auth rejection. A ~/.ssh default is best effort, and most of them
// are absent: a name that is not there is the normal case and is silent, but
// one that is there and will not load (wrong permissions, a passphrase this
// client cannot ask for) returns its error, so the caller can say the chain
// is weaker than it looks.
func keyFileAuth(path string, required bool) (ssh.AuthMethod, error) {
	if path == "" {
		return nil, nil
	}
	s, err := loadSigner(path)
	if err != nil {
		if !required && errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	return ssh.PublicKeys(s), nil
}

// passwordSource yields a secret at most once per connection attempt chain:
// TOKTOP_SSH_PASSWORD for headless runs, otherwise a terminal prompt. It
// remembers the answer so password and keyboard-interactive mechanisms share
// it without asking twice, and remembers why no answer was produced so an
// aborted prompt surfaces as its real cause instead of a generic auth failure.
type passwordSource struct {
	mu         sync.Mutex
	pw         string
	asked      bool
	challenges int   // keyboard-interactive prompts answered on this connection
	err        error // set when asked but no password could be obtained
}

var interactivePassword = func(t Target) (string, error) {
	// The prompt rides stderr, not stdout: stdout carries the dashboard (or
	// a capture of it), and diagnostics must never mix into either.
	fmt.Fprintf(os.Stderr, "toktop: password for %s: ", t.UserHost())
	b, err := term.ReadPassword(int(os.Stdin.Fd()))
	fmt.Fprintln(os.Stderr)
	if err != nil {
		return "", err
	}
	if len(b) == 0 {
		return "", fmt.Errorf("empty password")
	}
	return string(b), nil
}

// PasswordEnv is the variable holding the ssh password for headless runs.
// Exported so the startup warning that names a variable this run cannot use
// spells it the same way as the code that reads it, the way logcfg.LevelEnv
// is shared with the top-level command.
const PasswordEnv = "TOKTOP_SSH_PASSWORD"

// sshPasswordEnv reads TOKTOP_SSH_PASSWORD with the line ending a file-read
// leaves behind removed: `export TOKTOP_SSH_PASSWORD=$(cat id_rsa.pass)` keeps
// the newline, and the server would reject the password with a plain
// "permission denied" that names nothing about the cause. Only a trailing
// newline is stripped, so a password that genuinely ends in a space still
// authenticates.
func sshPasswordEnv() string {
	return strings.TrimRight(os.Getenv(PasswordEnv), "\r\n")
}

func (p *passwordSource) get(t Target) (string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.asked {
		if p.pw != "" {
			return p.pw, nil
		}
		return "", p.err
	}
	p.asked = true
	if v := sshPasswordEnv(); v != "" {
		p.pw = v
		return v, nil
	}
	// A wrapper that exports the variable empty is a misconfiguration the
	// generic message would hide by telling the operator to set a variable
	// they already set. Named in both branches: headless as the cause, on a
	// terminal as the reason the prompt is asking at all.
	_, set := os.LookupEnv(PasswordEnv)
	if !term.IsTerminal(int(os.Stdin.Fd())) {
		if set {
			p.err = fmt.Errorf("$%s is set but empty, and stdin is not a terminal to prompt on", PasswordEnv)
		} else {
			p.err = fmt.Errorf("no password available (stdin is not a terminal; set %s)", PasswordEnv)
		}
		return "", p.err
	}
	if set {
		fmt.Fprintf(os.Stderr, "toktop: $%s is set but empty; prompting for the password instead\n", PasswordEnv)
	}
	v, err := interactivePassword(t)
	if err != nil {
		p.err = fmt.Errorf("password prompt failed: %w", err)
		return "", p.err
	}
	p.pw = v
	return v, nil
}

// maxKeyboardInteractiveChallenges bounds how many keyboard-interactive
// prompts one connection may answer. The per-challenge shape is already
// refused (one non-echoing question), but a host that never satisfies the
// check can ask that same single question again and again, drawing the cached
// password from the source on every one of them. Two covers a password plus
// an OTP; the third is room for a factor the operator has not met yet before
// the chain stops.
const maxKeyboardInteractiveChallenges = 3

// authCallbacks turns a passwordSource into the two standard mechanisms so
// servers preferring either password or keyboard-interactive both work.
func (p *passwordSource) authCallbacks(t Target) []ssh.AuthMethod {
	get := func() (string, error) { return p.get(t) }
	pw := ssh.PasswordCallback(get)
	ki := ssh.KeyboardInteractive(func(_ string, _ string, questions []string, echos []bool) ([]string, error) {
		if err := p.claimChallenge(); err != nil {
			return nil, err
		}
		return answerPasswordPrompt(questions, echos, get)
	})
	return []ssh.AuthMethod{pw, ki}
}

// claimChallenge counts one keyboard-interactive prompt against the
// connection's budget, refusing the one past the cap. Counting separately
// from the per-challenge shape check is what closes the repeat: a host that
// asks a single question forever passes every one of them.
func (p *passwordSource) claimChallenge() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.challenges >= maxKeyboardInteractiveChallenges {
		return fmt.Errorf("keyboard-interactive: refusing prompt %d on this connection, at the cap of %d",
			p.challenges+1, maxKeyboardInteractiveChallenges)
	}
	p.challenges++
	return nil
}

// agentDialTimeout bounds the wait for the ssh-agent to answer a dial. It is
// one constant because the bound is the contract on every platform: a wedged
// ssh-agent (full backlog, unresponsive daemon) must not pin Connect past it,
// or a machine with an agent configured and no agent running never reaches the
// password prompt at all.
const agentDialTimeout = 2 * time.Second

// AgentSockEnv is the environment variable naming the ssh-agent socket.
// Exported so a caller that documents or warns about it spells it the way
// agentSock reads it, the way PasswordEnv is shared with the top-level
// command.
const AgentSockEnv = "SSH_AUTH_SOCK"

// platformAgentSock is the platform's default agent endpoint when
// AgentSockEnv is unset. Unix has none; Windows OpenSSH uses a named pipe
// and does not set the env var. Tests may replace it.
var platformAgentSock = defaultAgentSock

// agentSock is the socket ssh-agent is reached on. A trailing CR/LF is
// stripped, the rule sshPasswordEnv and githubToken apply to the other two
// environment secrets, because `export SSH_AUTH_SOCK=$(agent-socket-name)`
// leaves one behind. A socket named with a newline in it does not exist, so
// the dial fails and the run falls back to keys and then to a password
// prompt: a headless run that authenticated by agent until a wrapper started
// exporting the variable reports the prompt instead, which is the error
// naming nothing about the cause. A value that is only whitespace is the same
// misreading and resolves to the platform default rather than a path.
func agentSock() string {
	if s := core.TrimASCIIWS(os.Getenv(AgentSockEnv)); s != "" {
		return s
	}
	return platformAgentSock()
}

// answerPasswordPrompt fills one keyboard-interactive challenge with the
// SSH password. A hostile or 2FA server can ask several questions; answering
// all of them with the same secret would send the password to every prompt
// (and fail real OTP). An echoing prompt is not a password field.
func answerPasswordPrompt(questions []string, echos []bool, get func() (string, error)) ([]string, error) {
	if len(questions) != 1 {
		return nil, fmt.Errorf("keyboard-interactive: refusing %d prompts (want a single password prompt)", len(questions))
	}
	if len(echos) > 0 && echos[0] {
		return nil, errors.New("keyboard-interactive: refusing an echoing prompt")
	}
	s, err := get()
	if err != nil {
		return nil, err
	}
	return []string{s}, nil
}

// dialAgent is swappable in tests.
var dialAgent = func(sock string) (agent.Agent, func(), error) {
	c, err := dialAgentConn(sock)
	if err != nil {
		return nil, nil, err
	}
	return agent.NewClient(c), func() { c.Close() }, nil
}

// authMethods assembles the credential chain in preference order: explicit
// key file, config/default keys, then the agent if one is reachable. A
// load failure of the explicitly configured key aborts the chain: dialing
// without it could only end in a misleading credentials-rejected error.
//
// A default key or the agent that fails to load is skipped rather than
// fatal, but never silently: a key that exists and cannot be read and an
// agent socket that refuses the connection both leave the chain weaker,
// and the visible result is a rejection naming the host key instead. Each
// is audited with its own cause.
func (t Target) authMethods() ([]ssh.AuthMethod, func(), error) {
	cleanup := func() {}
	var methods []ssh.AuthMethod
	m, err := keyFileAuth(t.KeyFile, true)
	if err != nil {
		return nil, cleanup, fmt.Errorf("key %s: %w", t.KeyFile, err)
	}
	if m != nil {
		methods = append(methods, m)
	}
	// The ~/.ssh defaults are skipped for a config that wrote "IdentityFile
	// none", which is the file form of IdentitiesOnly: the operator turned the
	// default identities off for this host, and offering them anyway would put
	// a key in front of it that the configuration refused.
	if !t.NoIdentityFiles {
		for _, p := range defaultKeyPaths() {
			m, err := keyFileAuth(p, false)
			if err != nil {
				// The reason is folded to "~" before it is written, like every
				// other audit line here: a read failure carries the path it failed
				// on in full, and a path under $HOME names the account the line
				// is otherwise careful not to. The target rides along because
				// this is a per-connect condition, not a per-run one: the chain
				// is assembled for one ssh:// target at a time, and an operator
				// attaching three of them otherwise reads the same "default ssh
				// key unusable" line and cannot tell which connection is about
				// to fall back to a password prompt.
				audit().Warn("toktop: default ssh key unusable, continuing without it",
					"target", logcfg.RedactedField(t.LogHost(), logcfg.FieldCap),
					"port", t.Port,
					"key", core.RedactHome(p),
					"error", core.RedactHome(core.Snippet([]byte(err.Error()))))
				continue
			}
			if m != nil {
				methods = append(methods, m)
			}
		}
	}
	if sock := agentSock(); sock != "" {
		ag, ac, err := dialAgent(sock)
		if err != nil {
			// The socket is $SSH_AUTH_SOCK, environment input rather than a
			// constant, so it is capped and folded like the rest of the line's
			// text; the dial error names the same socket and is folded with it.
			// The target rides along for the reason the key line above gives:
			// the chain is built per connection, and without it an operator
			// cannot tell which target lost the agent and is about to be
			// authenticated with the rest of the chain alone.
			audit().Warn("toktop: ssh agent unreachable, continuing without it",
				"target", logcfg.RedactedField(t.LogHost(), logcfg.FieldCap),
				"port", t.Port,
				"socket", logcfg.Field(core.RedactHome(sock), logcfg.FieldCap),
				"error", core.RedactHome(core.Snippet([]byte(err.Error()))))
		} else {
			methods = append(methods, ssh.PublicKeysCallback(ag.Signers))
			old := cleanup
			cleanup = func() { old(); ac() }
		}
	}
	return methods, cleanup, nil
}

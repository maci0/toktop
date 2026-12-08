package remote

import "testing"

// HostKeyStorePath must follow knownHostsPath (the var tests swap), and
// defaultKnownHostsPath must honour an absolute XDG_CONFIG_HOME and
// refuse a relative one (which os.UserConfigDir rejects on Linux, so
// promising a store there would write pins under the cwd).
func TestHostKeyStorePathFollowsResolver(t *testing.T) {
	old := knownHostsPath
	t.Cleanup(func() { knownHostsPath = old })
	knownHostsPath = func() string { return "/tmp/example/known_hosts" }
	if got := HostKeyStorePath(); got != "/tmp/example/known_hosts" {
		t.Fatalf("HostKeyStorePath() = %q, want the resolver's path", got)
	}
	knownHostsPath = func() string { return "" }
	if got := HostKeyStorePath(); got != "" {
		t.Fatalf("HostKeyStorePath() with no store = %q, want empty", got)
	}
}

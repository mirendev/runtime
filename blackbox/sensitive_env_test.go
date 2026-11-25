//go:build blackbox

package blackbox

import (
	"testing"

	"miren.dev/runtime/blackbox/harness"
)

// TestSensitiveEnvStoredAsSecret checks the whole path of MIR-2144: a value set
// with -s lands in the secret store as a secret the app owns, the app's config
// holds only a reference, nothing in the CLI shows the value again, and the
// running container still sees it.
func TestSensitiveEnvStoredAsSecret(t *testing.T) {
	c := harness.NewCluster(t)
	m := harness.NewMiren(t, c)

	const (
		first  = "sensitive-before-change"
		second = "sensitive-after-change"
	)

	name := harness.DeployApp(t, m, harness.AppOptions{
		Testdata: "go-server",
	})
	path := name + "/SECRET_TOKEN"

	m.MustRun("env", "set", "-a", name, "-s", "SECRET_TOKEN="+first)

	// env get prints the whole reference; env list truncates long values.
	r := m.MustRun("env", "get", "SECRET_TOKEN", "-a", name)
	r.RequireContains(t, "cluster:"+path+"@")
	if r.OutputContains(first) {
		t.Fatalf("env get leaked the value:\nstdout: %s\nstderr: %s", r.Stdout, r.Stderr)
	}
	r = m.MustRun("env", "list", "-a", name)
	if r.OutputContains(first) {
		t.Fatalf("env list leaked the value:\nstdout: %s\nstderr: %s", r.Stdout, r.Stderr)
	}

	r = m.MustRun("secret", "list")
	r.RequireContains(t, path)

	r = m.Run("env", "get", "SECRET_TOKEN", "-a", name, "--unmask")
	if r.ExitCode == 0 {
		t.Fatalf("env get --unmask succeeded:\nstdout: %s", r.Stdout)
	}
	r.RequireContains(t, "--unmask has been removed")
	if r.OutputContains(first) {
		t.Fatalf("env get --unmask leaked the value:\nstdout: %s\nstderr: %s", r.Stdout, r.Stderr)
	}

	sandboxID := harness.GetSandboxID(t, m, name)
	r = m.MustRun("sandbox", "exec", sandboxID, "--", "printenv", "SECRET_TOKEN")
	r.RequireContains(t, first)

	// Setting it again stores a new version and rolls it out.
	m.MustRun("env", "set", "-a", name, "-s", "SECRET_TOKEN="+second)
	sandboxID = harness.GetSandboxID(t, m, name)
	r = m.MustRun("sandbox", "exec", sandboxID, "--", "printenv", "SECRET_TOKEN")
	r.RequireContains(t, second)

	// A deploy now builds with the sealed value, which the build resolves and
	// hands to BuildKit as a secret rather than a build arg.
	r = m.MustRun("deploy", "-a", name, "-d", m.ContainerPath(c.TestdataDir+"/go-server"), "--yes")
	if r.OutputContains(second) {
		t.Fatalf("deploy output leaked the value:\nstdout: %s\nstderr: %s", r.Stdout, r.Stderr)
	}
	sandboxID = harness.GetSandboxID(t, m, name)
	r = m.MustRun("sandbox", "exec", sandboxID, "--", "printenv", "SECRET_TOKEN")
	r.RequireContains(t, second)
}

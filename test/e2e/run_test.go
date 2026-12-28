package e2e

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/flobilosaurus/agent-env/internal/config"
)

func TestRunMappedProjectSetsHomeAndArgs(t *testing.T) {
	bin := buildAgentenv(t)
	cfg := t.TempDir()
	data := t.TempDir()
	project := t.TempDir()
	realBin := t.TempDir()
	rec := filepath.Join(t.TempDir(), "record")
	writeConfig(t, cfg, project, "customer-a")
	fakeAgent(t, realBin, "pi", "#!/bin/sh\nprintf 'HOME=%s\nPWD=%s\nARGS=%s\n' \"$HOME\" \"$PWD\" \"$*\" > \""+rec+"\"\nexit 0\n")
	cmd := exec.Command(bin, "run", "pi", "--foo", "bar baz")
	cmd.Dir = project
	cmd.Env = baseEnv(cfg, data, realBin)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("run failed: %v\n%s", err, out)
	}
	if !strings.Contains(string(out), "│ Profile  customer-a") || !strings.Contains(string(out), "│ Agent    pi") {
		t.Fatalf("missing banner: %s", out)
	}
	got, _ := os.ReadFile(rec)
	s := string(got)
	wantHome := filepath.Join(data, "profiles", "customer-a", "home")
	if !strings.Contains(s, "HOME="+wantHome) || !strings.Contains(s, "ARGS=--foo bar baz") {
		t.Fatalf("record wrong:\n%s", s)
	}
}

func TestRunSetsExplicitEnvironment(t *testing.T) {
	bin := buildAgentenv(t)
	cfg := t.TempDir()
	data := t.TempDir()
	project := t.TempDir()
	realBin := t.TempDir()
	rec := filepath.Join(t.TempDir(), "record")
	writeConfig(t, cfg, project, "customer-a")
	fakeAgent(t, realBin, "test-agent", "#!/bin/sh\nprintf 'DOCKER_CONFIG=%s\nARGS=%s\n' \"$DOCKER_CONFIG\" \"$*\" > \""+rec+"\"\n")
	dockerConfig := filepath.Join(t.TempDir(), ".docker")
	cmd := exec.Command(bin, "run", "--env", "DOCKER_CONFIG="+dockerConfig, "test-agent", "run", "pi")
	cmd.Dir = project
	cmd.Env = baseEnv(cfg, data, realBin)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("run failed: %v\n%s", err, out)
	}
	got, _ := os.ReadFile(rec)
	if !strings.Contains(string(got), "DOCKER_CONFIG="+dockerConfig) || !strings.Contains(string(got), "ARGS=run pi") {
		t.Fatalf("record wrong: %s", got)
	}
}

func TestRunSkipsWrapperBinAndPropagatesExit(t *testing.T) {
	bin := buildAgentenv(t)
	cfg := t.TempDir()
	data := t.TempDir()
	project := t.TempDir()
	wrap := filepath.Join(data, "bin")
	realBin := t.TempDir()
	os.MkdirAll(wrap, 0755)
	writeConfig(t, cfg, project, "p")
	fakeAgent(t, wrap, "pi", "#!/bin/sh\nexit 88\n")
	fakeAgent(t, realBin, "pi", "#!/bin/sh\nexit 7\n")
	cmd := exec.Command(bin, "run", "pi")
	cmd.Dir = project
	cmd.Env = baseEnv(cfg, data, wrap+string(os.PathListSeparator)+realBin)
	err := cmd.Run()
	if err == nil {
		t.Fatal("expected exit")
	}
	if ee := err.(*exec.ExitError); ee.ExitCode() != 7 {
		t.Fatalf("exit=%d", ee.ExitCode())
	}
}

func TestRunResolvesMiseShimWithoutReenteringWrapper(t *testing.T) {
	bin := buildAgentenv(t)
	for _, tc := range []struct {
		name, target, want string
	}{
		{"inactive", "missing", "fallback"},
		{"active", "active", "mise environment preserved"},
		{"wrapper alias", "alias", "fallback"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg, data, project := t.TempDir(), t.TempDir(), t.TempDir()
			wrap := filepath.Join(data, "bin")
			home := filepath.Join(data, "profiles", "p", "home")
			shims, realBin := t.TempDir(), t.TempDir()
			if err := os.MkdirAll(wrap, 0755); err != nil {
				t.Fatal(err)
			}
			writeConfig(t, cfg, project, "p")
			wrapper := fakeAgent(t, wrap, "pi", "#!/bin/sh\n"+
				"[ -z \"$SHIM_ENTERED\" ] || exit 88\n"+
				"exec \""+bin+"\" run pi \"$@\"\n")
			fakeAgent(t, realBin, "pi", "#!/bin/sh\nprintf 'fallback\\n'\n")

			mise := fakeAgent(t, t.TempDir(), "mise", `#!/bin/sh
case "${0##*/}" in
  mise)
    [ "$1" = which ] && [ "$HOME" = "$EXPECTED_HOME" ] && [ -x "$MISE_TARGET" ] || exit 1
    printf '%s\n' "$MISE_TARGET"
    ;;
  pi)
    export SHIM_ENTERED=1 MISE_VALUE='mise environment preserved'
    if [ -x "$MISE_TARGET" ]; then exec "$MISE_TARGET" "$@"; fi
    exec "$AGENTENV_HOME/bin/pi" "$@"
    ;;
esac
`)
			if err := os.Symlink(mise, filepath.Join(shims, "pi")); err != nil {
				t.Fatal(err)
			}
			targets := t.TempDir()
			fakeAgent(t, targets, "active", "#!/bin/sh\nprintf '%s\\n' \"$MISE_VALUE\"\n")
			if err := os.Symlink(wrapper, filepath.Join(targets, "alias")); err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command(wrapper, "--version")
			cmd.Dir = project
			cmd.Env = append(baseEnv(cfg, data, strings.Join([]string{wrap, shims, realBin}, string(os.PathListSeparator))),
				"MISE_TARGET="+filepath.Join(targets, tc.target), "EXPECTED_HOME="+home)
			out, err := cmd.CombinedOutput()
			if err != nil || !strings.HasSuffix(string(out), tc.want+"\n") {
				t.Fatalf("expected %q, got %v\n%s", tc.want, err, out)
			}
		})
	}
}

func TestRunUnmappedNonInteractiveFails(t *testing.T) {
	bin := buildAgentenv(t)
	cfg := t.TempDir()
	data := t.TempDir()
	project := t.TempDir()
	realBin := t.TempDir()
	fakeAgent(t, realBin, "pi", "#!/bin/sh\nexit 0\n")
	cmd := exec.Command(bin, "run", "pi")
	cmd.Dir = project
	cmd.Env = baseEnv(cfg, data, realBin)
	out, err := cmd.CombinedOutput()
	if err == nil {
		t.Fatal("expected fail")
	}
	if !strings.Contains(string(out), "no profile mapping") {
		t.Fatalf("unexpected: %s", out)
	}
	if _, err := os.Stat(filepath.Join(data, "profiles")); !os.IsNotExist(err) {
		t.Fatalf("profile side effect exists or stat failed: %v", err)
	}
}

func TestRunForceSelectNonInteractiveFailsWithoutMutatingMappingOrLaunching(t *testing.T) {
	bin := buildAgentenv(t)
	cfg := t.TempDir()
	data := t.TempDir()
	project := t.TempDir()
	realBin := t.TempDir()
	rec := filepath.Join(t.TempDir(), "record")
	writeConfig(t, cfg, project, "customer-a")
	fakeAgent(t, realBin, "pi", "#!/bin/sh\nprintf launched > \""+rec+"\"\n")
	cmd := exec.Command(bin, "run", "--select", "pi")
	cmd.Dir = project
	cmd.Env = baseEnv(cfg, data, realBin)
	out, err := cmd.CombinedOutput()
	if err == nil {
		t.Fatal("expected fail")
	}
	if !strings.Contains(string(out), "cannot select a profile in non-interactive mode") {
		t.Fatalf("unexpected: %s", out)
	}
	loaded, err := config.Load(filepath.Join(cfg, "agentenv", "config.toml"))
	if err != nil {
		t.Fatal(err)
	}
	key, _ := config.NormalizeProjectPath(project)
	if loaded.Projects[key] != "customer-a" {
		t.Fatalf("mapping changed: %+v", loaded.Projects)
	}
	if _, err := os.Stat(rec); !os.IsNotExist(err) {
		t.Fatalf("agent launched or stat failed: %v", err)
	}
}

func TestRunSelectAfterAgentIsPassthroughArgument(t *testing.T) {
	bin := buildAgentenv(t)
	cfg := t.TempDir()
	data := t.TempDir()
	project := t.TempDir()
	realBin := t.TempDir()
	rec := filepath.Join(t.TempDir(), "record")
	writeConfig(t, cfg, project, "customer-a")
	fakeAgent(t, realBin, "pi", "#!/bin/sh\nprintf 'ARGS=%s' \"$*\" > \""+rec+"\"\n")
	cmd := exec.Command(bin, "run", "pi", "--select")
	cmd.Dir = project
	cmd.Env = baseEnv(cfg, data, realBin)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("run failed: %v\n%s", err, out)
	}
	got, _ := os.ReadFile(rec)
	if !strings.Contains(string(got), "ARGS=--select") {
		t.Fatalf("arg not passed through: %s", got)
	}
}

func TestRunSelectWithoutAgentShowsUsageAndExits2(t *testing.T) {
	bin := buildAgentenv(t)
	cfg := t.TempDir()
	data := t.TempDir()
	realBin := t.TempDir()
	cmd := exec.Command(bin, "run", "--select")
	cmd.Env = baseEnv(cfg, data, realBin)
	out, err := cmd.CombinedOutput()
	if err == nil {
		t.Fatal("expected fail")
	}
	if ee := err.(*exec.ExitError); ee.ExitCode() != 2 {
		t.Fatalf("exit=%d output=%s", ee.ExitCode(), out)
	}
	if !strings.Contains(string(out), "Usage: agentenv run [--select] [--env KEY=VALUE]... <agent> [args...]") {
		t.Fatalf("missing usage: %s", out)
	}
}

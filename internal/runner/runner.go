package runner

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

type IO struct {
	Stdin  io.Reader
	Stdout io.Writer
	Stderr io.Writer
}

func LookupAgent(agent, wrapperBin string) (string, error) {
	return lookupAgent(agent, wrapperBin, os.Environ())
}

func LookupAgentForHome(agent, wrapperBin, home string, extraEnv map[string]string) (string, error) {
	return lookupAgent(agent, wrapperBin, withHomeAndExtra(os.Environ(), home, extraEnv))
}

func lookupAgent(agent, wrapperBin string, launchEnv []string) (string, error) {
	if agent == "" || strings.ContainsAny(agent, `/\`) {
		return "", fmt.Errorf("invalid agent name %q", agent)
	}
	pathEnv := os.Getenv("PATH")
	wrapperBin = filepath.Clean(wrapperBin)
	wrapper, _ := os.Stat(filepath.Join(wrapperBin, agent))
	for _, dir := range filepath.SplitList(pathEnv) {
		if dir == "" {
			continue
		}
		cleanDir := filepath.Clean(dir)
		if samePath(cleanDir, wrapperBin) {
			continue
		}
		candidate := filepath.Join(cleanDir, agent)
		if !isAgentExecutable(candidate, wrapper) {
			continue
		}
		if mise := miseShimTarget(candidate); mise != "" && !miseHasAgent(mise, agent, wrapper, launchEnv) {
			continue
		}
		return candidate, nil
	}
	return "", fmt.Errorf("real agent %q not found on PATH (skipping %s)", agent, wrapperBin)
}

// A symlink named after a tool that points to mise is a shim, not the tool itself.
func miseShimTarget(path string) string {
	if filepath.Base(path) == "mise" {
		return ""
	}
	target, err := os.Readlink(path)
	if err != nil || filepath.Base(target) != "mise" {
		return ""
	}
	if !filepath.IsAbs(target) {
		target = filepath.Join(filepath.Dir(path), target)
	}
	abs, _ := filepath.Abs(target)
	return abs
}

func miseHasAgent(mise, agent string, wrapper os.FileInfo, launchEnv []string) bool {
	// An inactive shim falls back to PATH, where it could reenter our wrapper.
	// Check under the same HOME as the launch; keep the active shim so it sets up its tool environment.
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, mise, "which", "--", agent)
	cmd.Env = launchEnv
	out, err := cmd.Output()
	if err != nil {
		return false
	}
	path := strings.TrimSpace(string(out))
	return filepath.IsAbs(path) && isAgentExecutable(path, wrapper) && miseShimTarget(path) == ""
}

func RunAgent(realPath string, args []string, home string, io IO) int {
	return RunAgentWithEnv(realPath, args, home, nil, io)
}

func RunAgentWithEnv(realPath string, args []string, home string, extraEnv map[string]string, io IO) int {
	cmd := exec.Command(realPath, args...)
	cmd.Env = withHomeAndExtra(os.Environ(), home, extraEnv)
	cmd.Stdin = io.Stdin
	cmd.Stdout = io.Stdout
	cmd.Stderr = io.Stderr
	if err := cmd.Run(); err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			return ee.ExitCode()
		}
		fmt.Fprintf(io.Stderr, "agentenv: failed to run %s: %v\n", realPath, err)
		return 127
	}
	return 0
}

func withHome(env []string, home string) []string {
	return withHomeAndExtra(env, home, nil)
}

func withHomeAndExtra(env []string, home string, extra map[string]string) []string {
	out := make([]string, 0, len(env)+1+len(extra))
	for _, e := range env {
		if strings.HasPrefix(e, "HOME=") {
			continue
		}
		if k, _, ok := strings.Cut(e, "="); ok {
			if _, replace := extra[k]; replace {
				continue
			}
		}
		out = append(out, e)
	}
	out = append(out, "HOME="+home)
	for k, v := range extra {
		out = append(out, k+"="+v)
	}
	return out
}

func isAgentExecutable(path string, wrapper os.FileInfo) bool {
	st, err := os.Stat(path)
	if err != nil || st.IsDir() || (wrapper != nil && os.SameFile(st, wrapper)) {
		return false
	}
	if runtime.GOOS == "windows" {
		return true
	}
	return st.Mode()&0o111 != 0
}

func samePath(a, b string) bool {
	aa, erra := filepath.Abs(a)
	bb, errb := filepath.Abs(b)
	if erra == nil {
		a = aa
	}
	if errb == nil {
		b = bb
	}
	return a == b
}

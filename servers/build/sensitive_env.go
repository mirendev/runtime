package build

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"miren.dev/runtime/pkg/stackbuild"
)

// mergeSensitiveIntoBuildSecrets adds each sensitive variable's value to the
// build's secrets session under the variable's own name, and returns where an
// auto-stack build should expose them. A Dockerfile build reads one with
// `RUN --mount=type=secret,id=NAME,env=NAME`.
//
// A [[build.secrets]] entry with the same id was declared on purpose, so it
// wins and the variable is left out.
func mergeSensitiveIntoBuildSecrets(values, buildSecrets map[string][]byte) ([]stackbuild.Secret, map[string][]byte) {
	if len(values) == 0 {
		return nil, buildSecrets
	}
	if buildSecrets == nil {
		buildSecrets = make(map[string][]byte, len(values))
	}

	var envSecrets []stackbuild.Secret
	for _, key := range slices.Sorted(maps.Keys(values)) {
		if _, declared := buildSecrets[key]; declared {
			continue
		}
		buildSecrets[key] = values[key]
		envSecrets = append(envSecrets, stackbuild.Secret{ID: key, Env: key})
	}
	return envSecrets, buildSecrets
}

// maxDockerfileScan bounds how much of a Dockerfile is read for ARG names. It
// only feeds a warning, so a pathological file is skipped rather than slurped.
const maxDockerfileScan = 1 << 20

var argLine = regexp.MustCompile(`(?i)^\s*ARG\s+(.+)$`)

// dockerfileSensitiveArgWarnings returns one message for each ARG the
// Dockerfile declares whose name matches a sensitive variable. Such a build used
// to receive the value as a build-arg and no longer does, so the ARG is now
// empty; the message says how to read it instead.
//
// It is best effort: a Dockerfile that can't be read produces no warnings, since
// the build itself reports that properly.
func dockerfileSensitiveArgWarnings(sourceDir, dockerfile string, sensitive map[string][]byte) []string {
	if len(sensitive) == 0 || dockerfile == "" {
		return nil
	}

	// Clean against a root so a "../" in app.toml can't point this outside the
	// build context.
	path := filepath.Join(sourceDir, filepath.Clean("/"+dockerfile))
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	content, err := io.ReadAll(io.LimitReader(f, maxDockerfileScan+1))
	if err != nil || len(content) > maxDockerfileScan {
		return nil
	}

	var warnings []string
	seen := map[string]bool{}
	sc := bufio.NewScanner(bytes.NewReader(content))
	sc.Buffer(make([]byte, 0, 64*1024), maxDockerfileScan)
	for sc.Scan() {
		m := argLine.FindStringSubmatch(sc.Text())
		if m == nil {
			continue
		}
		for _, field := range strings.Fields(m[1]) {
			name, _, _ := strings.Cut(field, "=")
			if _, ok := sensitive[name]; !ok || seen[name] {
				continue
			}
			seen[name] = true
			warnings = append(warnings, fmt.Sprintf(
				"Warning: %s declares ARG %s, but %s is a sensitive env var, and sensitive env vars are no longer passed to builds as build args, so the ARG will be empty. "+
					"Build args are saved in the image's layers and cache. To use the value during the build, read it from a secret mount instead: "+
					"RUN --mount=type=secret,id=%s,env=%s <command>",
				dockerfile, name, name, name, name))
		}
	}
	return warnings
}

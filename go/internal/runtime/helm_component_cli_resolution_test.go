// SPDX-License-Identifier: MIT
// Copyright (c) 2025-2026 eshu-hq

package runtime

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// runReconcileScriptWithBinaries runs the rendered activation reconcile script
// with the named stub executables on PATH. It exists so CLI resolution between
// eshu-admin (core 0.1.2+) and eshu (0.1.1) is proved by execution, not text.
func runReconcileScriptWithBinaries(t *testing.T, binaries map[string]string, script string, chartEnv, extra map[string]string, seed func(runtimeDir string)) scriptRun {
	t.Helper()

	dir := t.TempDir()
	binDir := filepath.Join(dir, "bin")
	runtimeDir := filepath.Join(dir, "runtime")
	for _, path := range []string{binDir, runtimeDir} {
		if err := os.MkdirAll(path, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for name, body := range binaries {
		if err := os.WriteFile(filepath.Join(binDir, name), []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	seed(runtimeDir)

	logPath := filepath.Join(dir, "calls.log")
	merged := map[string]string{}
	for name, value := range chartEnv {
		merged[name] = value
	}
	merged["RUNTIME_DIR"] = runtimeDir
	merged["STUB_LOG"] = logPath
	for name, value := range extra {
		merged[name] = value
	}
	env := []string{"PATH=" + binDir + ":/usr/bin:/bin"}
	for name, value := range merged {
		env = append(env, name+"="+value)
	}

	cmd := exec.Command("sh", "-c", script)
	cmd.Env = env
	out, err := cmd.CombinedOutput()
	result := scriptRun{output: string(out)}
	var exitErr *exec.ExitError
	switch {
	case err == nil:
	case errors.As(err, &exitErr):
		result.exit = exitErr.ExitCode()
	default:
		t.Fatalf("run reconcile script: %v", err)
	}
	if body, err := os.ReadFile(logPath); err == nil {
		result.calls = strings.Split(strings.TrimRight(string(body), "\n"), "\n")
	}
	return result
}

func TestHelmComponentActivationReconcileScriptPrefersEshuAdmin(t *testing.T) {
	t.Parallel()

	script, chartEnv := reconcileScript(t)
	listJSON := componentListJSON(listedComponent{scriptPagerDutyID, "0.1.0"})
	wrong := "#!/bin/sh\nprintf 'wrong-binary %s\\n' \"$*\" >> \"${STUB_LOG}\"\nexit 99\n"

	t.Run("eshu-admin alone runs on 0.1.2", func(t *testing.T) {
		t.Parallel()

		got := runReconcileScriptWithBinaries(t, map[string]string{"eshu-admin": stubEshu},
			script, chartEnv,
			map[string]string{"STUB_LIST_JSON": listJSON, "STUB_ENABLE_OUT": "enabled"},
			seedRuntime)
		if got.exit != 0 {
			t.Fatalf("exit = %d, want 0\noutput:\n%s", got.exit, got.output)
		}
		if len(got.calls) == 0 || strings.Contains(strings.Join(got.calls, "\n"), "wrong-binary") {
			t.Fatalf("eshu-admin stub was not invoked:\n%s", strings.Join(got.calls, "\n"))
		}
	})

	t.Run("eshu-admin wins when both binaries exist", func(t *testing.T) {
		t.Parallel()

		got := runReconcileScriptWithBinaries(t, map[string]string{"eshu-admin": stubEshu, "eshu": wrong},
			script, chartEnv,
			map[string]string{"STUB_LIST_JSON": listJSON, "STUB_ENABLE_OUT": "enabled"},
			seedRuntime)
		if got.exit != 0 {
			t.Fatalf("exit = %d, want 0\noutput:\n%s", got.exit, got.output)
		}
		if strings.Contains(strings.Join(got.calls, "\n"), "wrong-binary") {
			t.Fatalf("script invoked eshu instead of eshu-admin:\n%s", strings.Join(got.calls, "\n"))
		}
	})

	t.Run("eshu fallback runs on 0.1.1", func(t *testing.T) {
		t.Parallel()

		got := runReconcileScriptWithBinaries(t, map[string]string{"eshu": stubEshu},
			script, chartEnv,
			map[string]string{"STUB_LIST_JSON": listJSON, "STUB_ENABLE_OUT": "enabled"},
			seedRuntime)
		if got.exit != 0 {
			t.Fatalf("exit = %d, want 0\noutput:\n%s", got.exit, got.output)
		}
		if len(got.calls) == 0 {
			t.Fatal("fallback eshu stub was not invoked")
		}
	})
}

func TestHelmWorkflowCoordinatorReconcileScriptPrefersEshuAdmin(t *testing.T) {
	t.Parallel()

	script, chartEnv, pdHash, jiraHash := coordinatorReconcileFixture(t)
	validListJSON := componentListJSON(
		listedComponent{scriptPagerDutyID, "0.1.0"},
		listedComponent{scriptJiraID, "0.2.0"},
	)
	wrong := "#!/bin/sh\nprintf 'wrong-binary %s\\n' \"$*\" >> \"${STUB_LOG}\"\nexit 99\n"

	for _, tc := range []struct {
		name     string
		binaries map[string]string
	}{
		{name: "eshu-admin alone runs on 0.1.2", binaries: map[string]string{"eshu-admin": statefulStubEshu}},
		{name: "eshu-admin wins when both exist", binaries: map[string]string{"eshu-admin": statefulStubEshu, "eshu": wrong}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			root := t.TempDir()
			scriptPath := filepath.Join(root, "reconcile.sh")
			homeDir := filepath.Join(root, "components")
			binDir := filepath.Join(root, "bin")
			stateDir := filepath.Join(root, "state")
			logPath := filepath.Join(root, "calls.log")
			for _, d := range []string{homeDir, binDir, stateDir} {
				if err := os.MkdirAll(d, 0o755); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.WriteFile(scriptPath, []byte(script), 0o644); err != nil {
				t.Fatal(err)
			}
			for name, body := range tc.binaries {
				if err := os.WriteFile(filepath.Join(binDir, name), []byte(body), 0o755); err != nil {
					t.Fatal(err)
				}
			}
			seedCoordinatorImageDir(t, homeDir, pdHash)
			seedCoordinatorImageDir(t, homeDir, jiraHash)

			res := runCoordinatorReconcileScript(t, scriptPath, homeDir, binDir, stateDir, logPath, chartEnv, map[string]string{
				"STUB_LIST_JSON": validListJSON,
			})
			if res.exit != 0 {
				t.Fatalf("exit = %d\nstdout:\n%s\nstderr:\n%s", res.exit, res.stdout, res.stderr)
			}
			if len(res.calls) == 0 || strings.Contains(strings.Join(res.calls, "\n"), "wrong-binary") {
				t.Fatalf("eshu-admin stub was not invoked:\n%s", strings.Join(res.calls, "\n"))
			}
			want := wantCoordinatorReconcileCalls(homeDir, " --revoke-id bad.id --revoke-publisher badpub")
			if !slices.Equal(res.calls, want) {
				t.Fatalf("calls =\n%s\nwant\n%s", strings.Join(res.calls, "\n"), strings.Join(want, "\n"))
			}
		})
	}
}

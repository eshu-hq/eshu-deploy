// SPDX-License-Identifier: MIT
// Copyright (c) 2025-2026 eshu-hq

package runtime

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// statefulStubEshu models idempotent restart semantics across two passes: first
// enable writes a marker file and exits 0; subsequent enables for the same
// instance exit 1 with the CLI's exact already-enabled diagnostic unless an
// injected failure targets that instance.
const statefulStubEshu = `#!/bin/sh
printf '%s\n' "$*" >> "${STUB_LOG}"
case "$2" in
  grant)
    exit "${STUB_GRANT_EXIT:-0}"
    ;;
  install)
    exit "${STUB_INSTALL_EXIT:-0}"
    ;;
  list)
    printf '%s\n' "${STUB_LIST_JSON}"
    exit "${STUB_LIST_EXIT:-0}"
    ;;
  enable)
    comp="$3"
    inst=""
    prev=""
    for arg in "$@"; do
      if [ "${prev}" = "--instance" ]; then
        inst="${arg}"
        break
      fi
      prev="${arg}"
    done
    if [ -n "${STUB_ENABLE_FAIL_INSTANCE:-}" ] && [ "${STUB_ENABLE_FAIL_INSTANCE}" = "${inst}" ]; then
      printf '%s\n' "${STUB_ENABLE_FAIL_OUT:-registry write failed}"
      exit "${STUB_ENABLE_FAIL_EXIT:-7}"
    fi
    marker="${STUB_STATE_DIR}/${inst}.enabled"
    if [ -f "${marker}" ]; then
      printf 'activation "%s" is already enabled for component "%s" version "0.1.0"\n' "${inst}" "${comp}"
      exit 1
    fi
    : > "${marker}"
    printf 'enabled %s\n' "${inst}"
    exit 0
    ;;
  export-instances)
    exit "${STUB_EXPORT_EXIT:-0}"
    ;;
esac
`

type coordinatorScriptResult struct {
	exit   int
	stdout string
	stderr string
	calls  []string
}

func runCoordinatorReconcileScript(
	t *testing.T,
	scriptPath string,
	homeDir string,
	binDir string,
	stateDir string,
	logPath string,
	chartEnv map[string]string,
	extra map[string]string,
) coordinatorScriptResult {
	t.Helper()

	merged := map[string]string{
		"PATH":                binDir + ":/usr/bin:/bin",
		"STUB_LOG":            logPath,
		"STUB_STATE_DIR":      stateDir,
		"ESHU_COMPONENT_HOME": homeDir,
	}
	for k, v := range chartEnv {
		if k == "ESHU_COMPONENT_HOME" {
			continue
		}
		merged[k] = v
	}
	for k, v := range extra {
		merged[k] = v
	}
	env := make([]string, 0, len(merged))
	for k, v := range merged {
		env = append(env, k+"="+v)
	}

	var stdout, stderr bytes.Buffer
	cmd := exec.Command("sh", scriptPath)
	cmd.Env = env
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	res := coordinatorScriptResult{stdout: stdout.String(), stderr: stderr.String()}
	var exitErr *exec.ExitError
	switch {
	case err == nil:
	case errors.As(err, &exitErr):
		res.exit = exitErr.ExitCode()
	default:
		t.Fatalf("run coordinator reconcile.sh: %v", err)
	}
	if body, err := os.ReadFile(logPath); err == nil && len(body) > 0 {
		res.calls = strings.Split(strings.TrimRight(string(body), "\n"), "\n")
	}
	return res
}

func seedCoordinatorImageDir(t *testing.T, homeDir, hash string) string {
	t.Helper()

	dir := filepath.Join(homeDir, "runtime", "_images", hash)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "collector"), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "manifest.yaml"), []byte("kind: ComponentPackage\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "companion.txt"), []byte("seed-companion\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func coordinatorReconcileFixture(t *testing.T) (string, map[string]string, string, string) {
	t.Helper()

	secondPagerDuty := strings.Replace(pagerDutyActivationValues, "instanceId: pagerduty-a", "instanceId: pagerduty-b", 1)
	values := strings.Replace(
		componentActivationsValues(twoGrantPagerDuty, secondPagerDuty, jiraActivationValues),
		"  allowPublishers: example\n",
		"  allowPublishers: example\n  revokeIds: bad.id\n  revokePublishers: badpub\n",
		1,
	)
	manifests := renderComponentActivations(t, values)

	cm := requireHelmManifest(t, manifests, "ConfigMap", "eshu-workflow-coordinator-reconcile")
	script := helmString(helmMap(cm["data"])["reconcile.sh"])
	if script == "" {
		t.Fatal("ConfigMap/eshu-workflow-coordinator-reconcile missing reconcile.sh")
	}

	coord := requireHelmManifest(t, manifests, "Deployment", "eshu-workflow-coordinator")
	inits := helmMapSlice(helmPodSpec(t, coord)["initContainers"])
	reconcile := inits[len(inits)-1]
	chartEnv := map[string]string{}
	for name, entry := range helmEnvByName(reconcile) {
		if value, ok := entry["value"].(string); ok {
			chartEnv[name] = value
		}
	}

	pdHash := coordinatorSeedHash("ghcr.io/example/collector-pagerduty@"+activationPagerDutyDigest, nil, "")
	jiraHash := coordinatorSeedHash("ghcr.io/example/collector-jira@"+activationJiraDigest, nil, "")
	return script, chartEnv, pdHash, jiraHash
}

func wantCoordinatorReconcileCalls(homeDir, revokeFlags string) []string {
	installCall := func(inst string) string {
		return "component install " + filepath.Join(homeDir, "runtime", inst, "manifest.yaml") +
			" --component-home " + homeDir +
			" --trust-mode allowlist --allow-id " + scriptPagerDutyID + "," + scriptJiraID +
			" --allow-publisher example" + revokeFlags
	}
	listCall := "component list --component-home " + homeDir + " --json"
	enableCall := func(compID, inst string) string {
		return "component enable " + compID +
			" --component-home " + homeDir +
			" --instance " + inst +
			" --mode scheduled --claims --config /etc/eshu/component-activations/" + inst + ".yaml"
	}
	return []string{
		"component grant " + scriptPagerDutyID + " --component-home " + homeDir + " --version 0.1.0 --kind incident.record --schema-version 1.0.0 --schema-version 1.1.0 --scope pagerduty --expires-in 360h",
		"component grant " + scriptPagerDutyID + " --component-home " + homeDir + " --version 0.1.0 --kind incident.lifecycle_event --schema-version 1.0.0 --scope pagerduty --expires-in 720h",
		installCall("pagerduty-a"),
		listCall,
		enableCall(scriptPagerDutyID, "pagerduty-a"),
		// No grant repeats for pagerduty-b: grants dedupe by (component,
		// version, kind, scope) and were issued before pagerduty-a (#84).
		installCall("pagerduty-b"),
		listCall,
		enableCall(scriptPagerDutyID, "pagerduty-b"),
		installCall("jira-b"),
		listCall,
		enableCall(scriptJiraID, "jira-b"),
		"component export-instances --component-home " + homeDir +
			" --static-instances-env ESHU_COLLECTOR_INSTANCES_JSON --out /config/instances.json" +
			" --trust-mode allowlist --allow-id " + scriptPagerDutyID + "," + scriptJiraID +
			" --allow-publisher example" + revokeFlags,
	}
}

func TestHelmWorkflowCoordinatorReconcileScriptIdempotentAndFailClosed(t *testing.T) {
	t.Parallel()

	script, chartEnv, pdHash, jiraHash := coordinatorReconcileFixture(t)
	validListJSON := componentListJSON(
		listedComponent{scriptPagerDutyID, "0.1.0"},
		listedComponent{scriptJiraID, "0.2.0"},
	)

	newEnv := func(t *testing.T) (scriptPath, homeDir, binDir, stateDir, logPath string) {
		t.Helper()
		root := t.TempDir()
		scriptPath = filepath.Join(root, "reconcile.sh")
		homeDir = filepath.Join(root, "components")
		binDir = filepath.Join(root, "bin")
		stateDir = filepath.Join(root, "state")
		logPath = filepath.Join(root, "calls.log")
		for _, d := range []string{homeDir, binDir, stateDir} {
			if err := os.MkdirAll(d, 0o755); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.WriteFile(scriptPath, []byte(script), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(binDir, "eshu"), []byte(statefulStubEshu), 0o755); err != nil {
			t.Fatal(err)
		}
		return
	}

	assertSameInode := func(t *testing.T, a, b string) {
		t.Helper()
		ia, err := os.Stat(a)
		if err != nil {
			t.Fatalf("stat %s: %v", a, err)
		}
		ib, err := os.Stat(b)
		if err != nil {
			t.Fatalf("stat %s: %v", b, err)
		}
		if !os.SameFile(ia, ib) {
			t.Fatalf("%s and %s do not share an inode (expected hardlink)", a, b)
		}
	}

	t.Run("two-pass restart is idempotent and hardlinks share inode", func(t *testing.T) {
		t.Parallel()

		scriptPath, homeDir, binDir, stateDir, logPath := newEnv(t)
		pdSeedDir := seedCoordinatorImageDir(t, homeDir, pdHash)
		jiraSeedDir := seedCoordinatorImageDir(t, homeDir, jiraHash)

		extra := map[string]string{"STUB_LIST_JSON": validListJSON}
		wantCalls := wantCoordinatorReconcileCalls(homeDir, " --revoke-id bad.id --revoke-publisher badpub")
		pass1 := runCoordinatorReconcileScript(t, scriptPath, homeDir, binDir, stateDir, logPath, chartEnv, extra)
		if pass1.exit != 0 {
			t.Fatalf("pass 1 exit = %d\nstdout:\n%s\nstderr:\n%s", pass1.exit, pass1.stdout, pass1.stderr)
		}
		for _, inst := range []string{"pagerduty-a", "pagerduty-b"} {
			for _, file := range []string{"collector", "manifest.yaml", "companion.txt"} {
				assertSameInode(t, filepath.Join(pdSeedDir, file), filepath.Join(homeDir, "runtime", inst, file))
			}
		}
		for _, file := range []string{"collector", "manifest.yaml", "companion.txt"} {
			assertSameInode(t, filepath.Join(jiraSeedDir, file), filepath.Join(homeDir, "runtime", "jira-b", file))
		}
		if !slices.Equal(pass1.calls, wantCalls) {
			t.Fatalf("pass 1 eshu calls =\n%s\nwant\n%s", strings.Join(pass1.calls, "\n"), strings.Join(wantCalls, "\n"))
		}

		// Pass 2 on the same emptyDir and state: every enable returns the exact
		// already-enabled message and hardlinks re-link cleanly.
		pass2Log := filepath.Join(filepath.Dir(logPath), "calls-pass2.log")
		pass2 := runCoordinatorReconcileScript(t, scriptPath, homeDir, binDir, stateDir, pass2Log, chartEnv, extra)
		if pass2.exit != 0 {
			t.Fatalf("pass 2 exit = %d\nstdout:\n%s\nstderr:\n%s", pass2.exit, pass2.stdout, pass2.stderr)
		}
		if !slices.Equal(pass2.calls, wantCalls) {
			t.Fatalf("pass 2 eshu calls =\n%s\nwant\n%s", strings.Join(pass2.calls, "\n"), strings.Join(wantCalls, "\n"))
		}
		for _, inst := range []string{"pagerduty-a", "pagerduty-b", "jira-b"} {
			want := fmt.Sprintf("[reconcile-activations:%s] activation %s already enabled; continuing", inst, inst)
			if !strings.Contains(pass2.stdout, want) {
				t.Fatalf("pass 2 stdout missing %q:\n%s", want, pass2.stdout)
			}
		}
		assertSameInode(t, filepath.Join(pdSeedDir, "collector"), filepath.Join(homeDir, "runtime", "pagerduty-a", "collector"))
		assertSameInode(t, filepath.Join(jiraSeedDir, "collector"), filepath.Join(homeDir, "runtime", "jira-b", "collector"))
	})

	t.Run("empty revocations omit revoke flags on every install", func(t *testing.T) {
		t.Parallel()

		scriptPath, homeDir, binDir, stateDir, logPath := newEnv(t)
		seedCoordinatorImageDir(t, homeDir, pdHash)
		seedCoordinatorImageDir(t, homeDir, jiraHash)

		res := runCoordinatorReconcileScript(t, scriptPath, homeDir, binDir, stateDir, logPath, chartEnv, map[string]string{
			"STUB_LIST_JSON":    validListJSON,
			"REVOKE_IDS":        "",
			"REVOKE_PUBLISHERS": "",
		})
		if res.exit != 0 {
			t.Fatalf("exit = %d\nstdout:\n%s\nstderr:\n%s", res.exit, res.stdout, res.stderr)
		}
		wantCalls := wantCoordinatorReconcileCalls(homeDir, "")
		if !slices.Equal(res.calls, wantCalls) {
			t.Fatalf("eshu calls =\n%s\nwant\n%s", strings.Join(res.calls, "\n"), strings.Join(wantCalls, "\n"))
		}
	})

	t.Run("missing seed fails closed with per-instance stderr attribution", func(t *testing.T) {
		t.Parallel()

		scriptPath, homeDir, binDir, stateDir, logPath := newEnv(t)
		seedCoordinatorImageDir(t, homeDir, pdHash)
		// Omit jira seed dir so pagerduty-a and pagerduty-b succeed, then jira-b fails.
		res := runCoordinatorReconcileScript(t, scriptPath, homeDir, binDir, stateDir, logPath, chartEnv, map[string]string{
			"STUB_LIST_JSON": validListJSON,
		})
		if res.exit != 1 {
			t.Fatalf("exit = %d, want 1\nstderr:\n%s", res.exit, res.stderr)
		}
		if !strings.Contains(res.stderr, "[reconcile-activations:jira-b] seed image did not write") {
			t.Fatalf("stderr missing jira-b attribution:\n%s", res.stderr)
		}
	})

	t.Run("bad component version fails closed with per-instance stderr attribution", func(t *testing.T) {
		t.Parallel()

		scriptPath, homeDir, binDir, stateDir, logPath := newEnv(t)
		seedCoordinatorImageDir(t, homeDir, pdHash)
		seedCoordinatorImageDir(t, homeDir, jiraHash)

		badList := componentListJSON(
			listedComponent{scriptPagerDutyID, "0.1.0"},
			listedComponent{scriptJiraID, "9.9.9"},
		)
		res := runCoordinatorReconcileScript(t, scriptPath, homeDir, binDir, stateDir, logPath, chartEnv, map[string]string{
			"STUB_LIST_JSON": badList,
		})
		if res.exit != 1 {
			t.Fatalf("exit = %d, want 1\nstderr:\n%s", res.exit, res.stderr)
		}
		want := "[reconcile-activations:jira-b] seeded manifest is not " + scriptJiraID + "@0.2.0"
		if !strings.Contains(res.stderr, want) {
			t.Fatalf("stderr missing %q:\n%s", want, res.stderr)
		}
	})

	t.Run("unexpected enable error fails closed and preserves exit code", func(t *testing.T) {
		t.Parallel()

		scriptPath, homeDir, binDir, stateDir, logPath := newEnv(t)
		seedCoordinatorImageDir(t, homeDir, pdHash)
		seedCoordinatorImageDir(t, homeDir, jiraHash)

		res := runCoordinatorReconcileScript(t, scriptPath, homeDir, binDir, stateDir, logPath, chartEnv, map[string]string{
			"STUB_LIST_JSON":            validListJSON,
			"STUB_ENABLE_FAIL_INSTANCE": "pagerduty-b",
			"STUB_ENABLE_FAIL_OUT":      "registry locked",
			"STUB_ENABLE_FAIL_EXIT":     "7",
		})
		if res.exit != 7 {
			t.Fatalf("exit = %d, want 7\nstderr:\n%s", res.exit, res.stderr)
		}
		if !strings.Contains(res.stderr, "[reconcile-activations:pagerduty-b] eshu component enable failed (exit 7)") {
			t.Fatalf("stderr missing pagerduty-b failure attribution:\n%s", res.stderr)
		}
		// Fail closed: jira-b must not be reconciled after pagerduty-b fails.
		for _, call := range res.calls {
			if strings.Contains(call, "jira-b") {
				t.Fatalf("reconcile continued to jira-b after pagerduty-b failure: %s", call)
			}
		}
	})

	t.Run("already enabled message for another instance still fails closed", func(t *testing.T) {
		t.Parallel()

		scriptPath, homeDir, binDir, stateDir, logPath := newEnv(t)
		seedCoordinatorImageDir(t, homeDir, pdHash)
		seedCoordinatorImageDir(t, homeDir, jiraHash)

		res := runCoordinatorReconcileScript(t, scriptPath, homeDir, binDir, stateDir, logPath, chartEnv, map[string]string{
			"STUB_LIST_JSON":            validListJSON,
			"STUB_ENABLE_FAIL_INSTANCE": "pagerduty-b",
			"STUB_ENABLE_FAIL_OUT":      `activation "other" is already enabled for component "` + scriptPagerDutyID + `" version "0.1.0"`,
			"STUB_ENABLE_FAIL_EXIT":     "1",
		})
		if res.exit != 1 {
			t.Fatalf("exit = %d, want 1\nstderr:\n%s", res.exit, res.stderr)
		}
		if !strings.Contains(res.stderr, "[reconcile-activations:pagerduty-b] eshu component enable failed (exit 1)") {
			t.Fatalf("stderr missing pagerduty-b attribution:\n%s", res.stderr)
		}
	})

	t.Run("grant failure stops before install with per-instance stderr attribution", func(t *testing.T) {
		t.Parallel()

		scriptPath, homeDir, binDir, stateDir, logPath := newEnv(t)
		seedCoordinatorImageDir(t, homeDir, pdHash)
		seedCoordinatorImageDir(t, homeDir, jiraHash)

		res := runCoordinatorReconcileScript(t, scriptPath, homeDir, binDir, stateDir, logPath, chartEnv, map[string]string{
			"STUB_LIST_JSON":  validListJSON,
			"STUB_GRANT_EXIT": "3",
		})
		if res.exit != 3 {
			t.Fatalf("exit = %d, want 3\nstderr:\n%s", res.exit, res.stderr)
		}
		if !strings.Contains(res.stderr, "[reconcile-activations:pagerduty-a] eshu component grant failed (exit 3)") {
			t.Fatalf("stderr missing pagerduty-a grant failure attribution:\n%s", res.stderr)
		}
		for _, call := range res.calls {
			if strings.Contains(call, "component install") {
				t.Fatalf("install ran after grant failed: %s", call)
			}
		}
	})
}

// SPDX-License-Identifier: MIT
// Copyright (c) 2025-2026 eshu-hq

package runtime

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

const (
	gitSatelliteDefaultDigest   = "sha256:726df0ab8b7ee773f1d0adc073ee8f20f8eba467bae5d027621254f135f85c91"
	gitSatelliteDefaultImage    = "ghcr.io/eshu-hq/eshu-collector-git:v0.1.0@" + gitSatelliteDefaultDigest
	gitSatelliteDefaultImageRef = "ghcr.io/eshu-hq/eshu-collector-git@" + gitSatelliteDefaultDigest
	gitSatelliteDefaultBinary   = "/data/.eshu/collector-git/collector"
	gitSatelliteDefaultDestDir  = "/data/.eshu/collector-git"
	gitSatelliteImageExpr       = "${ESHU_COLLECTOR_GIT_IMAGE:-" + gitSatelliteDefaultImage + "}"
	gitSatelliteBinaryEnvExpr   = "${ESHU_COLLECTOR_GIT_SATELLITE_BINARY:-" + gitSatelliteDefaultBinary + "}"
)

func TestHelmIngesterGitSatelliteDefaultWiring(t *testing.T) {
	t.Parallel()

	if !digestedImageRef.MatchString(gitSatelliteDefaultImage) {
		t.Fatalf("git satellite default image %q must carry a full sha256 digest", gitSatelliteDefaultImage)
	}

	manifests := renderHelmChart(t)

	// Arbiter Fork 3.4: ingester remains a single StatefulSet pod sharing /data.
	for _, m := range manifests {
		if helmString(m["kind"]) == "Deployment" {
			name := helmString(helmMap(m["metadata"])["name"])
			if strings.Contains(name, "ingester") || strings.Contains(name, "collector-git") {
				t.Fatalf("unexpected Deployment %q: ingester must stay a single StatefulSet pod", name)
			}
		}
	}

	statefulSet := requireHelmManifest(t, manifests, "StatefulSet", "eshu")
	podSpec := helmPodSpec(t, statefulSet)
	inits := helmMapSlice(podSpec["initContainers"])
	if len(inits) != 2 {
		t.Fatalf("ingester initContainers length = %d, want 2 (workspace-setup, git-satellite-seed)", len(inits))
	}
	if got := helmString(inits[0]["name"]); got != "workspace-setup" {
		t.Fatalf("initContainers[0].name = %q, want %q", got, "workspace-setup")
	}

	seed := inits[1]
	if got := helmString(seed["name"]); got != "git-satellite-seed" {
		t.Fatalf("initContainers[1].name = %q, want %q", got, "git-satellite-seed")
	}
	if got := helmString(seed["image"]); got != gitSatelliteDefaultImage {
		t.Fatalf("git-satellite-seed image = %q, want %q", got, gitSatelliteDefaultImage)
	}
	if got := helmString(seed["imagePullPolicy"]); got != "IfNotPresent" {
		t.Fatalf("git-satellite-seed imagePullPolicy = %q, want %q", got, "IfNotPresent")
	}

	wantArgs := []string{"seed", "--dest", gitSatelliteDefaultDestDir, "--image-ref", gitSatelliteDefaultImageRef}
	if got := helmStringSlice(seed["args"]); !stringSlicesEqual(got, wantArgs) {
		t.Fatalf("git-satellite-seed args = %#v, want %#v", got, wantArgs)
	}

	secCtx := helmMap(seed["securityContext"])
	if got, want := secCtx["runAsNonRoot"], true; got != want {
		t.Fatalf("git-satellite-seed runAsNonRoot = %#v, want %v", got, want)
	}
	if got, want := secCtx["runAsUser"], 10001; got != want {
		t.Fatalf("git-satellite-seed runAsUser = %#v, want %d", got, want)
	}
	if got, want := secCtx["runAsGroup"], 10001; got != want {
		t.Fatalf("git-satellite-seed runAsGroup = %#v, want %d", got, want)
	}
	if got, want := secCtx["readOnlyRootFilesystem"], true; got != want {
		t.Fatalf("git-satellite-seed readOnlyRootFilesystem = %#v, want %v", got, want)
	}
	if got, want := secCtx["allowPrivilegeEscalation"], false; got != want {
		t.Fatalf("git-satellite-seed allowPrivilegeEscalation = %#v, want %v", got, want)
	}
	caps := helmMap(secCtx["capabilities"])
	if got, want := helmStringSlice(caps["drop"]), []string{"ALL"}; !stringSlicesEqual(got, want) {
		t.Fatalf("git-satellite-seed dropped capabilities = %#v, want %#v", got, want)
	}

	mounts := map[string]string{}
	for _, m := range helmMapSlice(seed["volumeMounts"]) {
		mounts[helmString(m["name"])] = helmString(m["mountPath"])
	}
	if got := mounts["data"]; got != "/data" {
		t.Fatalf("git-satellite-seed data mount = %q, want /data", got)
	}
	if got := mounts["tmp"]; got != "/tmp" {
		t.Fatalf("git-satellite-seed tmp mount = %q, want /tmp", got)
	}

	ingester := requireHelmContainer(t, statefulSet, "ingester")
	env := helmEnvByName(ingester)
	assertHelmLiteralEnv(t, env, "ESHU_COLLECTOR_GIT_SATELLITE_BINARY", gitSatelliteDefaultBinary)
}

func TestHelmIngesterGitSatelliteOptOutAndCustomBinaryPath(t *testing.T) {
	t.Parallel()

	t.Run("enabled=false omits init container and env var", func(t *testing.T) {
		t.Parallel()

		manifests := renderHelmChart(t, "--set", "ingester.gitSatellite.enabled=false")
		statefulSet := requireHelmManifest(t, manifests, "StatefulSet", "eshu")
		inits := helmMapSlice(helmPodSpec(t, statefulSet)["initContainers"])
		for _, init := range inits {
			if helmString(init["name"]) == "git-satellite-seed" {
				t.Fatal("git-satellite-seed init container rendered when ingester.gitSatellite.enabled=false")
			}
		}
		env := helmEnvByName(requireHelmContainer(t, statefulSet, "ingester"))
		if _, ok := env["ESHU_COLLECTOR_GIT_SATELLITE_BINARY"]; ok {
			t.Fatal("ESHU_COLLECTOR_GIT_SATELLITE_BINARY rendered when ingester.gitSatellite.enabled=false")
		}
	})

	t.Run("empty binaryPath omits env var while keeping seed dir", func(t *testing.T) {
		t.Parallel()

		manifests := renderHelmChart(t, "--set-string", "ingester.gitSatellite.binaryPath=")
		statefulSet := requireHelmManifest(t, manifests, "StatefulSet", "eshu")
		inits := helmMapSlice(helmPodSpec(t, statefulSet)["initContainers"])
		if len(inits) != 2 || helmString(inits[1]["name"]) != "git-satellite-seed" {
			t.Fatalf("expected git-satellite-seed init container, got %#v", inits)
		}
		wantArgs := []string{"seed", "--dest", gitSatelliteDefaultDestDir, "--image-ref", gitSatelliteDefaultImageRef}
		if got := helmStringSlice(inits[1]["args"]); !stringSlicesEqual(got, wantArgs) {
			t.Fatalf("git-satellite-seed args = %#v, want %#v", got, wantArgs)
		}
		env := helmEnvByName(requireHelmContainer(t, statefulSet, "ingester"))
		if _, ok := env["ESHU_COLLECTOR_GIT_SATELLITE_BINARY"]; ok {
			t.Fatal("ESHU_COLLECTOR_GIT_SATELLITE_BINARY rendered when ingester.gitSatellite.binaryPath is empty")
		}
	})

	t.Run("custom binaryPath updates both --dest and env var", func(t *testing.T) {
		t.Parallel()

		customPath := "/data/.eshu/custom-git/collector"
		manifests := renderHelmChart(t, "--set-string", "ingester.gitSatellite.binaryPath="+customPath)
		statefulSet := requireHelmManifest(t, manifests, "StatefulSet", "eshu")
		inits := helmMapSlice(helmPodSpec(t, statefulSet)["initContainers"])
		if len(inits) != 2 {
			t.Fatalf("initContainers length = %d, want 2", len(inits))
		}
		wantArgs := []string{"seed", "--dest", "/data/.eshu/custom-git", "--image-ref", gitSatelliteDefaultImageRef}
		if got := helmStringSlice(inits[1]["args"]); !stringSlicesEqual(got, wantArgs) {
			t.Fatalf("git-satellite-seed args = %#v, want %#v", got, wantArgs)
		}
		env := helmEnvByName(requireHelmContainer(t, statefulSet, "ingester"))
		assertHelmLiteralEnv(t, env, "ESHU_COLLECTOR_GIT_SATELLITE_BINARY", customPath)
	})

	t.Run("disabled with empty digest renders cleanly", func(t *testing.T) {
		t.Parallel()

		manifests := renderHelmChart(
			t,
			"--set", "ingester.gitSatellite.enabled=false",
			"--set-string", "ingester.gitSatellite.image.digest=",
		)
		requireHelmManifest(t, manifests, "StatefulSet", "eshu")
	})
}

func TestHelmIngesterGitSatelliteValidationFailsClosed(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		args    []string
		wantErr string
	}{
		{
			name:    "empty digest",
			args:    []string{"--set-string", "ingester.gitSatellite.image.digest="},
			wantErr: "ingester.gitSatellite.image.digest",
		},
		{
			name:    "malformed digest",
			args:    []string{"--set-string", "ingester.gitSatellite.image.digest=v0.1.0"},
			wantErr: "digest",
		},
		{
			name:    "tag smuggled into repository",
			args:    []string{"--set-string", "ingester.gitSatellite.image.repository=ghcr.io/eshu-hq/eshu-collector-git:v0.1.0"},
			wantErr: "repository",
		},
		{
			name:    "binaryPath outside /data",
			args:    []string{"--set-string", "ingester.gitSatellite.binaryPath=/tmp/collector"},
			wantErr: "ingester.gitSatellite.binaryPath",
		},
		{
			name:    "binaryPath not ending in collector",
			args:    []string{"--set-string", "ingester.gitSatellite.binaryPath=/data/.eshu/collector-git/other"},
			wantErr: "ingester.gitSatellite.binaryPath",
		},
		{
			name:    "binaryPath traversal",
			args:    []string{"--set-string", "ingester.gitSatellite.binaryPath=/data/../tmp/collector"},
			wantErr: "ingester.gitSatellite.binaryPath",
		},
		{
			name:    "duplicate env in global env",
			args:    []string{"--set-string", "env.ESHU_COLLECTOR_GIT_SATELLITE_BINARY=/usr/local/bin/eshu-collector-git-satellite"},
			wantErr: "ESHU_COLLECTOR_GIT_SATELLITE_BINARY",
		},
		{
			name:    "duplicate env in ingester.env",
			args:    []string{"--set-string", "ingester.env.ESHU_COLLECTOR_GIT_SATELLITE_BINARY=/usr/local/bin/eshu-collector-git-satellite"},
			wantErr: "ESHU_COLLECTOR_GIT_SATELLITE_BINARY",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			out := renderHelmChartFailure(t, tc.args...)
			if !strings.Contains(out, tc.wantErr) {
				t.Fatalf("helm template failure = %q, want substring %q", out, tc.wantErr)
			}
		})
	}
}

func TestComposeGitSatelliteWiring(t *testing.T) {
	t.Parallel()

	t.Run("raw env interpolation defaults", func(t *testing.T) {
		t.Parallel()

		for _, file := range []string{"docker-compose.yaml", "docker-compose.neo4j.yml"} {
			t.Run(file, func(t *testing.T) {
				t.Parallel()

				doc := readComposeDocument(t, file)
				seed := requireComposeService(t, doc, "git-satellite-seed")
				if seed.Image != gitSatelliteImageExpr {
					t.Fatalf("%s git-satellite-seed image = %q, want %q", file, seed.Image, gitSatelliteImageExpr)
				}
				if seed.User != "10001:10001" {
					t.Fatalf("%s git-satellite-seed user = %q, want 10001:10001", file, seed.User)
				}
				if seed.Restart != "no" {
					t.Fatalf("%s git-satellite-seed restart = %q, want no", file, seed.Restart)
				}
				assertComposeDependencyCondition(t, seed, "workspace-setup", "service_completed_successfully")

				for _, svcName := range []string{"bootstrap-index", "ingester"} {
					svc := requireComposeService(t, doc, svcName)
					assertComposeEnv(t, svc, "ESHU_COLLECTOR_GIT_SATELLITE_BINARY", gitSatelliteBinaryEnvExpr)
					assertComposeDependencyCondition(t, svc, "git-satellite-seed", "service_completed_successfully")
				}
			})
		}
	})

	t.Run("rendered stacks", func(t *testing.T) {
		t.Parallel()

		cases := []struct {
			name string
			args []string
		}{
			{
				name: "default",
				args: []string{"-f", filepath.Join("compose", "docker-compose.yaml")},
			},
			{
				name: "neo4j",
				args: []string{"-f", filepath.Join("compose", "docker-compose.neo4j.yml")},
			},
			{
				name: "remote-e2e",
				args: []string{
					"--env-file", ".env.remote-e2e.example",
					"-f", filepath.Join("compose", "docker-compose.remote-e2e.yaml"),
				},
			},
		}

		wantCmd := fmt.Sprint([]string{"seed", "--dest", gitSatelliteDefaultDestDir, "--image-ref", gitSatelliteDefaultImageRef})

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()

				doc := renderComposeConfig(t, tc.args...)
				seed, ok := doc.Services["git-satellite-seed"]
				if !ok {
					t.Fatalf("%s missing git-satellite-seed service", tc.name)
				}
				if seed.Image != gitSatelliteDefaultImage {
					t.Fatalf("%s git-satellite-seed image = %q, want %q", tc.name, seed.Image, gitSatelliteDefaultImage)
				}
				if got := fmt.Sprint(seed.Command); got != wantCmd {
					t.Fatalf("%s git-satellite-seed command = %s, want %s", tc.name, got, wantCmd)
				}
				for _, svcName := range []string{"bootstrap-index", "ingester"} {
					svc, ok := doc.Services[svcName]
					if !ok {
						t.Fatalf("%s missing %s service", tc.name, svcName)
					}
					if got := svc.Environment["ESHU_COLLECTOR_GIT_SATELLITE_BINARY"]; got != gitSatelliteDefaultBinary {
						t.Fatalf("%s %s ESHU_COLLECTOR_GIT_SATELLITE_BINARY = %q, want %q", tc.name, svcName, got, gitSatelliteDefaultBinary)
					}
				}
			})
		}
	})
}

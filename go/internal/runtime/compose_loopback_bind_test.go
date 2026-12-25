// SPDX-License-Identifier: MIT
// Copyright (c) 2025-2026 eshu-hq

package runtime

import (
	"fmt"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

type composeRenderedPortsDoc struct {
	Services map[string]struct {
		Ports []struct {
			HostIP    string `yaml:"host_ip"`
			Published string `yaml:"published"`
			Target    int    `yaml:"target"`
			Protocol  string `yaml:"protocol"`
		} `yaml:"ports"`
	} `yaml:"services"`
}

func renderComposePortsConfig(t *testing.T, extraEnv map[string]string, args ...string) composeRenderedPortsDoc {
	t.Helper()

	if _, err := exec.LookPath("docker"); err != nil {
		t.Fatalf("docker is required on PATH: %v", err)
	}

	root := deployRepositoryRoot(t)
	cmdArgs := append([]string{"compose"}, args...)
	cmdArgs = append(cmdArgs, "config")
	cmd := exec.Command("docker", cmdArgs...)
	cmd.Dir = root

	env := make([]string, 0, len(cmd.Environ())+len(extraEnv)+1)
	for _, kv := range cmd.Environ() {
		if strings.HasPrefix(kv, "ESHU_BIND_ADDR=") {
			continue
		}
		env = append(env, kv)
	}
	env = append(env, "ESHU_DEPLOY_CHECKOUT="+root)
	for k, v := range extraEnv {
		env = append(env, k+"="+v)
	}
	cmd.Env = env

	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("docker %s failed: %v\n%s", strings.Join(cmdArgs, " "), err, string(out))
	}

	var doc composeRenderedPortsDoc
	if err := yaml.Unmarshal(out, &doc); err != nil {
		t.Fatalf("unmarshal compose config: %v", err)
	}
	return doc
}

func collectComposeProfiles(doc composeDocument) []string {
	seen := make(map[string]struct{})
	for _, svc := range doc.Services {
		for _, p := range svc.Profiles {
			seen[p] = struct{}{}
		}
	}
	profiles := make([]string, 0, len(seen))
	for p := range seen {
		profiles = append(profiles, p)
	}
	slices.Sort(profiles)
	return profiles
}

// TestComposeDefaultStackBindsAllPortsToLoopback pins eshu-deploy#93: every
// published port across every service (including profile services) in
// compose/docker-compose.yaml defaults to 127.0.0.1 via
// ${ESHU_BIND_ADDR:-127.0.0.1}: and honors an explicit ESHU_BIND_ADDR override.
func TestComposeDefaultStackBindsAllPortsToLoopback(t *testing.T) {
	t.Parallel()

	rawDoc := readComposeDocument(t, "docker-compose.yaml")
	rawPortCount := 0
	for name, svc := range rawDoc.Services {
		for _, rawPort := range svc.Ports {
			spec := fmt.Sprint(rawPort)
			if !strings.HasPrefix(spec, "${ESHU_BIND_ADDR:-127.0.0.1}:") {
				t.Fatalf("service %q port %q must be prefixed with ${ESHU_BIND_ADDR:-127.0.0.1}:", name, spec)
			}
			rawPortCount++
		}
	}
	if rawPortCount == 0 {
		t.Fatal("expected at least one published port in compose/docker-compose.yaml")
	}

	composeArgs := []string{"-f", filepath.Join("compose", "docker-compose.yaml")}
	for _, profile := range collectComposeProfiles(rawDoc) {
		composeArgs = append(composeArgs, "--profile", profile)
	}

	t.Run("default render binds every published port to 127.0.0.1", func(t *testing.T) {
		t.Parallel()

		rendered := renderComposePortsConfig(t, nil, composeArgs...)
		checked := 0
		for name, svc := range rendered.Services {
			for _, port := range svc.Ports {
				if port.HostIP != "127.0.0.1" {
					t.Fatalf("service %q published port %s->%d host_ip = %q, want 127.0.0.1", name, port.Published, port.Target, port.HostIP)
				}
				checked++
			}
		}
		if checked != rawPortCount {
			t.Fatalf("rendered published port count = %d, want %d (all services including profiles)", checked, rawPortCount)
		}
	})

	t.Run("ESHU_BIND_ADDR=0.0.0.0 overrides every published port cleanly", func(t *testing.T) {
		t.Parallel()

		rendered := renderComposePortsConfig(t, map[string]string{"ESHU_BIND_ADDR": "0.0.0.0"}, composeArgs...)
		checked := 0
		for name, svc := range rendered.Services {
			for _, port := range svc.Ports {
				if port.HostIP != "0.0.0.0" {
					t.Fatalf("service %q published port %s->%d host_ip = %q, want 0.0.0.0", name, port.Published, port.Target, port.HostIP)
				}
				checked++
			}
		}
		if checked != rawPortCount {
			t.Fatalf("rendered published port count = %d, want %d", checked, rawPortCount)
		}
	})
}

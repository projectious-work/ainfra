// Package integration_test runs certified templates through the compiled CLI
// and the real OpenTofu provider against simulated provider APIs.
package integration_test

import (
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/projectious-work/ainfra/test/hcloudmock"
)

func TestHetznerLifecycleLeavesNothingBehind(t *testing.T) {
	t.Parallel()
	d := deployHetzner(t)
	want := map[string]int{"firewalls": 2, "networks": 1, "placement_groups": 1, "servers": 5, "ssh_keys": 1}

	d.setVariables(t, "worker_count = 1", "enable_temporary_bastion = true")
	applied := d.planAndApply(t)
	d.requireResources(t, want)

	d.ainfra(t, "output", "--run", applied)
	d.ainfra(t, "inventory", "--run", applied)
	inventory := d.artifact(t, applied, "inventory.yaml")
	for _, host := range []string{"control-01", "control-02", "control-03", "worker-01"} {
		if !strings.Contains(inventory, "ainfra-mock-"+host) {
			t.Errorf("inventory misses %s:\n%s", host, inventory)
		}
	}
	if strings.Contains(inventory, "203.0.113.") {
		t.Errorf("inventory exposes a public address:\n%s", inventory)
	}

	if summary := d.summary(t, d.plan(t)); summary.changes() != 0 {
		t.Errorf("second plan is not empty: %+v", summary)
	}

	d.setVariables(t, "worker_count = 1", "enable_temporary_bastion = false")
	d.planAndApply(t)
	want["servers"], want["firewalls"] = 4, 1
	d.requireResources(t, want)

	d.planAndDestroy(t)
	d.requireResources(t, map[string]int{})
}

func TestHetznerRateLimitIsRetried(t *testing.T) {
	t.Parallel()
	d := deployHetzner(t)
	d.inject(t, hcloudmock.Fault{
		Mode: hcloudmock.FaultError, Method: "POST", Path: "/v1/servers",
		Times: 2, Status: 429, Code: "rate_limit_exceeded",
	})
	d.planAndApply(t)
	limited := slices.DeleteFunc(d.api.Requests(), func(r hcloudmock.Request) bool { return r.Status != 429 })
	if len(limited) != 2 {
		t.Errorf("rate-limited requests = %v, want 2", limited)
	}
	d.requireResources(t, map[string]int{"firewalls": 1, "networks": 1, "placement_groups": 1, "servers": 3, "ssh_keys": 1})
}

func TestHetznerPartialFailureIsReportedAndRecoverable(t *testing.T) {
	t.Parallel()
	for name, fault := range map[string]hcloudmock.Fault{
		"capacity shortage": {
			Mode: hcloudmock.FaultError, Method: "POST", Path: "/v1/servers",
			Skip: 1, Status: 412, Code: "resource_unavailable",
		},
		"failed action": {Mode: hcloudmock.FaultFailAction, Method: "POST", Path: "/v1/servers", Skip: 1},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			d := deployHetzner(t)
			d.inject(t, fault)
			output, err := d.run("apply", "--plan", d.plan(t), "--format", "json")
			if err == nil {
				t.Fatalf("apply succeeded despite the injected fault:\n%s", output)
			}
			if d.api.Resources()["servers"] == 0 {
				t.Fatal("the fault was meant to leave a partial deployment")
			}

			d.planAndApply(t)
			d.requireResources(t, map[string]int{"firewalls": 1, "networks": 1, "placement_groups": 1, "servers": 3, "ssh_keys": 1})
			d.planAndDestroy(t)
			d.requireResources(t, map[string]int{})
		})
	}
}

func TestMain(m *testing.M) {
	if os.Getenv(enableVariable) != "1" {
		os.Exit(m.Run())
	}
	os.Exit(runWithBinary(m))
}

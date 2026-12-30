package integration_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// awsResources returns the expected resources for a number of servers. AWS
// creates a route table and a security group with the VPC, and a volume with
// each server.
func awsResources(servers, zones, securityGroups int) map[string]int {
	return map[string]int{
		"instances": servers, "volumes": servers,
		"vpcs": 1, "subnets": zones, "internet_gateways": 1, "route_tables": 2,
		"security_groups": securityGroups, "placement_groups": 1,
	}
}

func TestAWSLifecycleLeavesNothingBehind(t *testing.T) {
	t.Parallel()
	d := deployAWS(t, "worker_count = 1", "enable_temporary_bastion = true")
	applied := d.planAndApply(t)
	d.requireAWS(t, awsResources(5, 3, 3))
	requireOwnershipTags(t, d.state(t))

	d.ainfra(t, "output", "--run", applied)
	d.ainfra(t, "inventory", "--run", applied)
	inventory := d.artifact(t, applied, "inventory.yaml")
	for _, host := range []string{"control-01", "control-02", "control-03", "worker-01"} {
		if !strings.Contains(inventory, "ainfra-mock-"+host) {
			t.Errorf("inventory misses %s:\n%s", host, inventory)
		}
	}
	if strings.Contains(inventory, "bastion") {
		t.Errorf("inventory contains the bastion:\n%s", inventory)
	}
	for _, match := range regexp.MustCompile(`ansible_host: "?([0-9.]+)`).FindAllStringSubmatch(inventory, -1) {
		if !strings.HasPrefix(match[1], "10.42.") {
			t.Errorf("inventory exposes the address %s", match[1])
		}
	}

	if summary := d.summary(t, d.plan(t)); summary.changes() != 0 {
		t.Errorf("second plan is not empty: %+v", summary)
	}

	d.setAWSVariables(t, "worker_count = 1", "enable_temporary_bastion = false")
	removal := d.summary(t, d.planAndApply(t))
	if removal.Delete == 0 || removal.changes() != removal.Delete {
		t.Errorf("removing the bastion must only delete: %+v", removal)
	}
	d.requireAWS(t, awsResources(4, 3, 2))

	d.setAWSVariables(t, "worker_count = 1", "root_volume_size = 50", `server_type = "t3.large"`)
	resized := d.summary(t, d.planAndApply(t))
	if resized.Update != 4 || resized.changes() != 4 {
		t.Errorf("resizing must update the four nodes in place: %+v", resized)
	}

	d.planAndDestroy(t)
	d.requireAWS(t, map[string]int{})
	requireDocumentedPermissions(t, d.state(t).Actions)
}

// requireOwnershipTags checks that an operator finds every billable or
// security-relevant resource by its tags.
func requireOwnershipTags(t *testing.T, state awsState) {
	t.Helper()
	for kind, items := range state.Resources {
		untagged := 0
		for _, tags := range items {
			if tags["managed-by"] != "ainfra" || tags["environment"] != "mock" {
				untagged++
			}
		}
		allowed := 0
		if kind == "route_tables" {
			allowed = 1 // The main table that AWS creates with the VPC.
		}
		if untagged > allowed {
			t.Errorf("%d %s have no ownership tags: %v", untagged, kind, items)
		}
	}
}

func requireDocumentedPermissions(t *testing.T, actions []string) {
	t.Helper()
	contents, err := os.ReadFile(filepath.Join(awsTemplatePath, "docs", "iam-policy.json"))
	if err != nil {
		t.Fatal(err)
	}
	var policy struct {
		Statement []struct{ Action []string }
	}
	if err := json.Unmarshal(contents, &policy); err != nil {
		t.Fatal(err)
	}
	var allowed []string
	for _, statement := range policy.Statement {
		allowed = append(allowed, statement.Action...)
	}
	for _, action := range actions {
		// AWS allows this call to every identity.
		if action != "GetCallerIdentity" && !slices.Contains(allowed, "ec2:"+action) {
			t.Errorf("docs/iam-policy.json misses ec2:%s", action)
		}
	}
}

func TestAWSPartialFailureIsRecoverable(t *testing.T) {
	t.Parallel()
	d := deployAWS(t)
	d.injectAWS(t, awsFault{Action: "RunInstances", Skip: 1, Times: 1, Status: 400, Code: "VcpuLimitExceeded"})
	if output, err := d.run("apply", "--plan", d.plan(t)); err == nil {
		t.Fatalf("apply succeeded despite the injected fault:\n%s", output)
	}
	if created := len(d.state(t).Resources["instances"]); created != 2 {
		t.Fatalf("instances after the fault = %d, want 2", created)
	}
	d.planAndApply(t)
	d.requireAWS(t, awsResources(3, 3, 2))
	d.planAndDestroy(t)
	d.requireAWS(t, map[string]int{})
}

func TestAWSDestroyWorksWithoutTheImage(t *testing.T) {
	t.Parallel()
	d := deployAWS(t, "control_plane_count = 1", "enable_temporary_bastion = true")
	d.planAndApply(t)
	d.control(t, "withdraw", map[string]string{"image": awsImageAMD64})
	if output, err := d.run("plan"); err == nil {
		t.Fatalf("planning with a withdrawn image succeeded:\n%s", output)
	}
	d.planAndDestroy(t)
	d.requireAWS(t, map[string]int{})
}

func TestAWSSingleZoneARM64Target(t *testing.T) {
	t.Parallel()
	d := deployAWS(t, "control_plane_count = 1", `availability_zones = ["eu-central-1b"]`,
		`server_type = "t4g.medium"`, `image_id = "`+awsImageARM64+`"`)
	applied := d.planAndApply(t)
	d.requireAWS(t, awsResources(1, 1, 2))
	d.ainfra(t, "output", "--run", applied)
	result := d.artifact(t, applied, "output.json")
	if !strings.Contains(result, `"arm64"`) || strings.Contains(result, `"amd64"`) {
		t.Errorf("target platform is not arm64:\n%s", result)
	}
}

func TestAWSRefusesWrongAccountAndImageBeforeAnyChange(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct{ variable, message string }{
		"other account":        {`account_id = "210987654321"`, "AWS account ID not allowed"},
		"Debian 12":            {`image_id = "` + awsImageDebian12 + `"`, "image_id must be an official Debian 13 image"},
		"unknown image":        {`image_id = "ami-0123456789abcdeff"`, "image_id must be an official Debian 13 image"},
		"architecture differs": {`server_type = "t4g.medium"`, "does not fit the instance type"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			d := deployAWS(t, test.variable)
			if output, err := d.run("plan"); err == nil {
				t.Fatalf("planning succeeded:\n%s", output)
			}
			// ainfra does not repeat the output of OpenTofu, so the cause is
			// checked with the documented direct command.
			if output := d.nativePlanError(t); !strings.Contains(output, test.message) {
				t.Errorf("error does not explain the cause %q:\n%s", test.message, output)
			}
			d.requireAWS(t, map[string]int{})
		})
	}
}

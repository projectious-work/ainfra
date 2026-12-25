package credentials_test

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/projectious-work/ainfra/test/baomock"
	"github.com/projectious-work/ainfra/test/mcptest"
)

// long skips tests that wait for real lifetimes, which take over a minute.
func long(t *testing.T) {
	t.Helper()
	if os.Getenv(longVariable) != "1" {
		t.Skipf("set %s=1 or run scripts/test-infra", longVariable)
	}
}

// tool finds a program that only some tests need.
func tool(t *testing.T, name string) string {
	t.Helper()
	path, err := exec.LookPath(name)
	if err != nil {
		if os.Getenv(longVariable) == "1" {
			t.Fatalf("%s is required", name)
		}
		t.Skipf("%s is not installed", name)
	}
	if path, err = filepath.EvalSymlinks(path); err != nil {
		t.Fatal(err)
	}
	return path
}

// encrypt creates an age key and an encrypted file, and returns the profile.
func (f *fixture) encrypt(plain string) string {
	f.t.Helper()
	keys := f.path("config/sops/age/keys.txt")
	if _, err := os.Stat(keys); err != nil {
		if err := os.MkdirAll(filepath.Dir(keys), 0o700); err != nil {
			f.t.Fatal(err)
		}
		if output, err := exec.Command(tool(f.t, "age-keygen"), "-o", keys).CombinedOutput(); err != nil {
			f.t.Fatalf("age-keygen: %v\n%s", err, output)
		}
	}
	_, rest, _ := strings.Cut(f.read(keys), "public key: ")
	recipient, _, _ := strings.Cut(rest, "\n")
	f.write(f.path("plain.yaml"), plain, 0o600)
	encrypted, err := exec.Command(tool(f.t, "sops"), "encrypt", "--age", recipient, f.path("plain.yaml")).Output()
	if err != nil {
		f.t.Fatal("sops encrypt: ", err)
	}
	f.write(f.path("secrets.yaml"), string(encrypted), 0o600)
	f.environment["AINFRA_SOPS_PATH"] = tool(f.t, "sops")
	return "\n  main:\n    provider: sops\n    file: " + f.path("secrets.yaml") + "\n    key: "
}

const plainSecrets = "tokens:\n  - name: api\n    value: " + secret + "\n  - 12345678\nshort: \"1234567\"\nlines: \"first line\\nsecond\"\n"

func TestSOPSLifecycle(t *testing.T) {
	t.Parallel()
	f := start(t, tofuSlot, apiBinding, environmentProfile)
	profile := f.encrypt(plainSecrets)
	key := "[tokens, 0, value]"
	f.setProfiles(profile + key)
	f.ok("deploy", "--plan", f.plan())
	f.ok("destroy", "--plan", f.plan("--destroy"))
	if got := f.children("API_TOKEN=" + secret); got != "plan show apply plan show apply" {
		t.Errorf("children with the credential: %s", got)
	}
	f.requireNowhere()

	run := f.plan()
	f.forget()
	encrypted := f.read(f.path("secrets.yaml"))
	f.encrypt(plainSecrets)
	f.refused("E6006", 5, "apply", "--plan", run)
	f.write(f.path("secrets.yaml"), encrypted, 0o600)

	f.setProfiles(profile + "[lines]")
	f.refused("E6005", 1, "apply", "--plan", run)
	f.setProfiles(profile + key)

	sops := f.environment["AINFRA_SOPS_PATH"]
	f.write(filepath.Join(f.tools, "sops"), "#!/bin/sh\nexec "+sops+" \"$@\"\n", 0o700)
	delete(f.environment, "AINFRA_SOPS_PATH") // Found through PATH.
	f.refused("E6006", 5, "apply", "--plan", run)
	for _, version := range []string{"sops 3.8.1", "unknown"} {
		f.write(filepath.Join(f.tools, "sops"), "#!/bin/sh\necho '"+version+"'\n", 0o700)
		f.refused("E6004", 3, "apply", "--plan", run)
	}
	if got := f.run("doctor", "deployment").check("deployment.credential-executables"); got.Status != "fail" || got.Code != "AINFRA-E6004" {
		t.Errorf("doctor: %+v", got)
	}
	f.environment["AINFRA_SOPS_PATH"] = sops
	if f.engines() != "" {
		t.Errorf("started engines: %s", f.engines())
	}
	f.ok("apply", "--plan", run)

	f.forget()
	for _, key := range []string{"[tokens]", "[tokens, 0]", "[tokens, 1]", "[tokens, 9, value]", "[absent]", "[short]", "[lines]"} {
		f.setProfiles(profile + key)
		if done := f.run("plan"); done.exit != 1 || done.codes() != "E6005" {
			t.Errorf("key %s: exit=%d %s", key, done.exit, done.text)
		}
	}
	f.requireNoPlanning()
}

func TestHangingSOPSIsStopped(t *testing.T) {
	t.Parallel()
	long(t)
	f := start(t, tofuSlot, apiBinding, environmentProfile)
	f.setProfiles(f.encrypt(plainSecrets) + "[short]")
	delete(f.environment, "AINFRA_SOPS_PATH")
	f.write(filepath.Join(f.tools, "sops"), "#!/bin/sh\ncase \"$*\" in *--version*) echo 'sops 3.9.0'; exit 0 ;; esac\nexec sleep 300\n", 0o700)
	started := time.Now()
	f.refused("E6005", 1, "plan")
	if elapsed := time.Since(started); elapsed < time.Minute || elapsed > 90*time.Second {
		t.Errorf("sops was stopped after %s", elapsed)
	}
}

const (
	dynamicBody = `
    engine: dynamic
    mount: database
    path: creds/app
    minimumLifetime: 2m
    field: `
	pairSlots = tofuSlot + `
    - name: user
      description: user name of the same lease
      engine: tofu
      phases: [plan, apply]
      delivery: {environment: API_USER}
    - name: late
      description: credential that only apply uses
      engine: tofu
      phases: [apply]
      delivery: {environment: LATE_TOKEN}`
	pairBindings = "\n    api: main\n    user: user\n    late: late"
	// ordinary leases outlive the minimum and need a renewal after 65 s.
	ordinary = 125 * time.Second
	// wait keeps a child running and lets it end on an interruption.
	wait = `trap 'exit 1' INT TERM; n=0; while [ $n -lt %SECONDS% ]; do sleep 1; n=$((n+1)); done; trap - INT TERM`
)

func waiting(seconds string) string { return strings.Replace(wait, "%SECONDS%", seconds, 1) }

// dynamic prepares a deployment whose slot api uses a dynamic password.
func dynamic(t *testing.T, slots, auth string, lease baomock.Dynamic) (*fixture, *baomock.Server) {
	t.Helper()
	f := start(t, slots, "", "")
	server, profile := f.bao(auth, dynamicBody)
	server.Change(func(s *baomock.Server) {
		s.PutDynamic("database/creds/app", lease)
		s.PutDynamic("database/creds/late", lease)
	})
	profiles := profile + "password"
	f.setBindings(apiBinding)
	if slots == pairSlots {
		f.setBindings(pairBindings)
		profiles += strings.Replace(profile, "main:", "user:", 1) + "username" +
			strings.NewReplacer("main:", "late:", "creds/app", "creds/late").Replace(profile) + "password"
	}
	f.setProfiles(profiles)
	return f, server
}

func TestDynamicCredentialsShareOneLease(t *testing.T) {
	t.Parallel()
	f, server := dynamic(t, pairSlots, "jwt", baomock.Dynamic{TTL: ordinary, RenewTTL: ordinary})
	run := f.plan()
	if server.Count("database/creds/app") != 1 || server.Count("database/creds/late") != 0 {
		t.Errorf("planning created %d and %d leases", server.Count("database/creds/app"), server.Count("database/creds/late"))
	}
	if got := f.children("API_USER=dynamic-user-"); got != "plan show" {
		t.Errorf("children with the credential: %s", got)
	}
	contents := f.read(f.path("control/children"))
	_, user, _ := strings.Cut(contents, "API_USER=dynamic-user-")
	number, _, _ := strings.Cut(user, "\n")
	if got := f.children("API_TOKEN=dynamic-password-" + number); got != "plan show" {
		t.Errorf("the pair %s does not belong together: %s", number, got)
	}
	f.ok("apply", "--plan", run)
	if server.Leases() != 0 || len(server.Tokens()) != 1 {
		t.Errorf("leases=%d tokens=%v", server.Leases(), server.Tokens())
	}
	f.requireNowhere("dynamic-password-"+number, "issued-token-1")
}

func TestDynamicCredentialIsRenewed(t *testing.T) {
	t.Parallel()
	long(t)
	for _, auth := range []string{"", "jwt"} {
		t.Run("auth="+auth, func(t *testing.T) {
			t.Parallel()
			f, server := dynamic(t, tofuSlot, auth, baomock.Dynamic{TTL: ordinary, RenewTTL: ordinary})
			server.Change(func(s *baomock.Server) {
				s.Login.TTL = ordinary
				// Another program keeps this token alive.
				s.SetToken("static-token", baomock.Token{Policies: []string{"reader"}, TTL: ordinary})
			})
			run := f.plan()
			f.hook("apply", waiting("70"))
			before := server.Count("auth/token/renew-self")
			f.ok("apply", "--plan", run)
			if server.Count("sys/leases/renew") == 0 || server.Leases() != 0 {
				t.Errorf("renewals=%d leases=%d", server.Count("sys/leases/renew"), server.Leases())
			}
			renewed := server.Count("auth/token/renew-self") > before
			if renewed != (auth != "") || strings.Join(server.Tokens(), " ") != "static-token" {
				t.Errorf("token renewed: %v, tokens: %v", renewed, server.Tokens())
			}
			if auth == "" && server.Count("sys/leases/revoke") != 2 {
				t.Errorf("revoked leases: %d", server.Count("sys/leases/revoke"))
			}
		})
	}
}

func TestLostCredentialInterruptsTheEngine(t *testing.T) {
	t.Parallel()
	long(t)
	for name, renewal := range map[string]time.Duration{"failed renewal": 0, "renewal without extension": 50 * time.Second} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f, server := dynamic(t, tofuSlot, "jwt", baomock.Dynamic{TTL: ordinary, RenewTTL: renewal})
			run := f.plan()
			f.hook("apply", waiting("100"))
			lost := f.refused("E6007", 6, "apply", "--plan", run)
			if lost.Result.ExecutionOutcome != "interrupted" || !lost.Result.Recovery.InspectionRequired {
				t.Errorf("result: %s", lost.text)
			}
			if server.Leases() != 0 || len(server.Tokens()) != 1 {
				t.Errorf("leases=%d tokens=%v", server.Leases(), server.Tokens())
			}
		})
	}
	t.Run("while planning", func(t *testing.T) {
		t.Parallel()
		f, _ := dynamic(t, tofuSlot, "jwt", baomock.Dynamic{TTL: ordinary})
		f.hook("plan", waiting("100"))
		f.refused("E6005", 1, "plan")
		f.requireNoRuns()
	})
}

func (f *fixture) requireNoRuns() {
	f.t.Helper()
	records, err := filepath.Glob(filepath.Join(f.runs(), "*", "plan-record.json"))
	if err != nil || len(records) != 0 {
		f.t.Errorf("published plans: %v %v", records, err)
	}
}

func TestShortLeaseStopsBeforeTheEngine(t *testing.T) {
	t.Parallel()
	f, server := dynamic(t, tofuSlot, "jwt", baomock.Dynamic{TTL: ordinary})
	run := f.plan()
	f.forget()
	server.Change(func(s *baomock.Server) { s.PutDynamic("database/creds/app", baomock.Dynamic{TTL: 90 * time.Second}) })
	f.refused("E6005", 1, "apply", "--plan", run)
	if f.engines() != "" || server.Leases() != 0 {
		t.Errorf("engines=%s leases=%d", f.engines(), server.Leases())
	}
	server.Change(func(s *baomock.Server) {
		s.PutDynamic("database/creds/app", baomock.Dynamic{TTL: 90 * time.Second, RenewTTL: ordinary})
	})
	f.ok("apply", "--plan", run)
}

func TestFailedRevocation(t *testing.T) {
	t.Parallel()
	failing := func(server *baomock.Server, fail bool) {
		server.Change(func(s *baomock.Server) {
			s.Fail = func(request baomock.Request) int {
				if fail && request.Path == "sys/leases/revoke" {
					return 500
				}
				return 0
			}
		})
	}
	lease := baomock.Dynamic{TTL: ordinary, RenewTTL: ordinary}
	t.Run("after planning and apply", func(t *testing.T) {
		t.Parallel()
		f, server := dynamic(t, tofuSlot, "", lease)
		failing(server, true)
		run := f.refused("E6008", 1, "plan").Result.RunID
		if run == "" {
			t.Fatal("the plan was not published")
		}
		applied := f.refused("E6008", 1, "apply", "--plan", run)
		if applied.Result.ExecutionOutcome != "succeeded" {
			t.Errorf("result: %s", applied.text)
		}
	})
	t.Run("between init and plan", func(t *testing.T) {
		t.Parallel()
		f, server := dynamic(t, strings.Replace(tofuSlot, "[plan,", "[init, plan,", 1), "", lease)
		failing(server, true)
		f.refused("E6008", 1, "plan")
		if f.engines() != "init" {
			t.Errorf("started engines: %s", f.engines())
		}
		f.requireNoRuns()
	})
	t.Run("between apply and configure", func(t *testing.T) {
		t.Parallel()
		f, server := dynamic(t, tofuSlot, "", lease)
		run := f.plan()
		f.forget()
		failing(server, true)
		stopped := f.refused("E6008", 1, "deploy", "--plan", run)
		if !stopped.Result.Recovery.InspectionRequired || f.engines() != "apply" {
			t.Errorf("engines=%s result: %s", f.engines(), stopped.text)
		}
	})
}

func TestMCPKeepsTheApprovalWhenTheSourceFails(t *testing.T) {
	t.Parallel()
	f := start(t, tofuSlot+ansibleSlot, "\n    api: main\n    host: main", environmentProfile)
	server, profile := f.bao("jwt", kvBody)
	storeSecret(server)
	f.setProfiles(profile)
	approver := mcptest.NewApprover(t)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	process := f.command("mcp", "serve", "--stdio", "--capability", "planning", "--capability", "deployment",
		"--capability", "destruction", "--authorization-trust", approver.TrustPath)
	client := mcptest.Connect(t, ctx, process)
	// call checks that no result describes the profile.
	call := func(tool string, arguments map[string]any) string {
		t.Helper()
		response, err := client.Session.CallTool(ctx, &mcp.CallToolParams{Name: tool, Arguments: arguments})
		if err != nil {
			t.Fatal(err)
		}
		contents, err := json.Marshal(response)
		if err != nil {
			t.Fatal(err)
		}
		requireAbsent(t, tool, string(contents), "127.0.0.1", "app/token", f.path("jwt"), "OPERATOR_TOKEN")
		if strings.Contains(string(contents), `"role"`) {
			t.Errorf("%s names a role: %s", tool, contents)
		}
		return string(contents)
	}
	plan := func(intent string) mcptest.Identity {
		t.Helper()
		var identity mcptest.Identity
		client.Must("ainfra.plan.create", map[string]any{"intent": intent}, &identity)
		return identity
	}
	fail := func(fail bool) {
		server.Change(func(s *baomock.Server) {
			s.Fail = func(baomock.Request) int {
				if fail {
					return 400
				}
				return 0
			}
		})
	}
	execute := func(operation string, identity mcptest.Identity) {
		t.Helper()
		approved := approver.Approve(f.project, operation, identity.RunID, identity.PlanDigest)
		f.forget()
		fail(true)
		if contents := call("ainfra."+operation+".execute", approved); !strings.Contains(contents, "AINFRA-E6005") {
			t.Errorf("%s: %s", operation, contents)
		}
		if f.engines() != "" {
			t.Errorf("%s started engines: %s", operation, f.engines())
		}
		fail(false)
		if contents := call("ainfra."+operation+".execute", approved); !strings.Contains(contents, `"ok":true`) {
			t.Errorf("%s with the same approval: %s", operation, contents)
		}
	}
	applied := plan("apply")
	execute("apply", applied)
	f.ok("output", "--run", applied.RunID)
	f.ok("inventory", "--run", applied.RunID)
	execute("configure", applied)
	f.returns(versionTwo)
	deployed := plan("apply")
	execute("deploy", deployed)
	if contents := call("ainfra.target.export", map[string]any{"runId": deployed.RunID}); !strings.Contains(contents, `"address":"10.0.0.2"`) {
		t.Errorf("target export: %s", contents)
	}
	execute("destroy", plan("destroy"))
	call("ainfra.deployment.inspect", map[string]any{})

	resource, err := client.Session.ReadResource(ctx, &mcp.ReadResourceParams{URI: "ainfra://credentials/v1"})
	if err != nil {
		t.Fatal(err)
	}
	var got, want any
	if json.Unmarshal([]byte(resource.Contents[0].Text), &got) != nil ||
		json.Unmarshal([]byte(f.read("../../docs/specs/deployment-credentials/v1/examples/credential-capabilities.json")), &want) != nil {
		t.Fatal("the capabilities are not valid JSON")
	}
	left, _ := json.Marshal(got)
	right, _ := json.Marshal(want)
	if string(left) != string(right) {
		t.Errorf("capabilities differ from the specification: %s", left)
	}
}

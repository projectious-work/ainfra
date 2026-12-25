package credentials_test

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/projectious-work/ainfra/test/baomock"
)

const apiBinding = "\n    api: main"

func TestTemplateWithoutSlotsKeepsItsBehavior(t *testing.T) {
	t.Parallel()
	f := start(t, "", "", "")
	f.environment["HCLOUD_TOKEN"] = "provider-token"
	run := f.plan()
	if strings.Contains(f.read(filepath.Join(f.runs(), run, "plan-record.json")), `"credentials"`) {
		t.Error("the plan record of a template without slots names credentials")
	}
	f.ok("deploy", "--plan", run)
	if got := f.children("HCLOUD_TOKEN="); got != "init plan show apply" {
		t.Errorf("children with HCLOUD_TOKEN: %s", got)
	}
	f.ok("destroy", "--plan", f.plan("--destroy"))
}

func TestPlanRecordWithoutCredentialsIsRefusedForSlots(t *testing.T) {
	t.Parallel()
	f := start(t, tofuSlot, apiBinding, environmentProfile)
	run := f.plan()
	path := filepath.Join(f.runs(), run, "plan-record.json")
	before, _, found := strings.Cut(f.read(path), `"credentials"`)
	if !found {
		t.Fatal("the plan record has no credentials")
	}
	f.write(path, strings.TrimRight(before, " \n,")+"\n}\n", 0o600)
	f.forget()
	f.refused("E6006", 5, "apply", "--plan", run)
	if f.engines() != "" {
		t.Errorf("started engines: %s", f.engines())
	}
}

func TestEnvironmentCredentialReachesOnlyDeclaredChildren(t *testing.T) {
	t.Parallel()
	f := start(t, tofuSlot+ansibleSlot, apiBinding+"\n    host: hosts", environmentProfile+`
  hosts:
    provider: environment
    variable: HOST_SOURCE`)
	f.environment["HOST_SOURCE"] = "configuration-token"
	f.environment["HCLOUD_TOKEN"] = "provider-token"
	run := f.plan()
	f.ok("deploy", "--plan", run)
	f.ok("destroy", "--plan", f.plan("--destroy"))
	for text, want := range map[string]string{
		"API_TOKEN=" + secret:            "plan show apply plan show apply",
		"HOST_TOKEN=configuration-token": "configure configure",
		"unrelated-credential":           "", "OPERATOR_TOKEN": "", "HOST_SOURCE": "", "provider-token": "",
	} {
		if got := f.children(text); got != want {
			t.Errorf("children with %s: %q, want %q", text, got, want)
		}
	}
	bindings := f.credentials(run)
	if len(bindings) != 2 || bindings[0]["slot"] != "api" || fmt.Sprint(bindings[0]["authority"]) !=
		"map[kind:operator-managed variable:OPERATOR_TOKEN]" {
		t.Errorf("credentials in the plan record: %v", bindings)
	}
	f.requireNowhere("configuration-token")

	f.forget()
	for _, value := range []string{"", "unset"} {
		if f.environment["OPERATOR_TOKEN"] = value; value == "unset" {
			delete(f.environment, "OPERATOR_TOKEN")
		}
		f.refused("E6005", 1, "plan")
	}
	if doctor := f.run("doctor", "deployment").check("deployment.credential-profiles"); doctor.Status != "warning" || doctor.Code != "AINFRA-E6005" {
		t.Errorf("doctor: %+v", doctor)
	}
	// The host slot is checked before the first engine as well.
	f.environment["OPERATOR_TOKEN"] = secret
	delete(f.environment, "HOST_SOURCE")
	f.refused("E6005", 1, "plan")
	f.requireNoPlanning()
}

func TestInvalidContractsAreRefusedBeforeAnyChild(t *testing.T) {
	t.Parallel()
	slot := func(delivery string) string {
		return strings.Replace(tofuSlot, "{environment: API_TOKEN}", delivery, 1)
	}
	invalid := map[string]string{
		"two slots with one name":        tofuSlot + tofuSlot,
		"two slots with one destination": tofuSlot + strings.Replace(tofuSlot, "name: api", "name: other", 1),
		"provider in a template":         tofuSlot + "\n      provider: sops",
		"two deliveries":                 slot("{environment: API_TOKEN, file: API_TOKEN_FILE}"),
		"phase of another engine":        strings.Replace(tofuSlot, "[plan, apply, destroy]", "[configure]", 1),
	}
	for _, name := range []string{"HOME", "path", "SHELL", "ENV", "BASH_ENV", "IFS", "TMPDIR", "LANG",
		"SSL_CERT_FILE", "SSL_CERT_DIR", "NODE_OPTIONS", "LC_ALL", "LD_PRELOAD", "DYLD_INSERT_LIBRARIES",
		"PYTHONPATH", "PERL5LIB", "GIT_SSH", "ANSIBLE_CONFIG", "AINFRA_CONFIG", "TF_VAR_x", "https_proxy"} {
		invalid["reserved "+name] = slot("{environment: " + name + "}")
		invalid["reserved file "+name] = slot("{file: " + name + "}")
	}
	f := prepare(t, "", "", "")
	for name, slots := range invalid {
		f.setSlots(slots)
		done := f.run("template", "lock")
		if done.exit != 2 || done.codes() != "E6001" {
			t.Errorf("%s: exit=%d\n%s", name, done.exit, done.text)
		}
		if doctor := f.run("doctor", "template", f.template); doctor.exit != 2 || doctor.codes() != "E6001" {
			t.Errorf("doctor for %s: exit=%d\n%s", name, doctor.exit, doctor.text)
		}
	}
	for _, name := range []string{"TF_TOKEN_example_com", "TF_HTTP_USERNAME", "TF_HTTP_PASSWORD"} {
		f := prepare(t, slot("{environment: "+name+"}"), "", "")
		f.ok("template", "lock")
	}
	if f.children("") != "" {
		t.Errorf("started children: %s", f.children(""))
	}
}

func TestInvalidBindingsAndProfilesAreRefused(t *testing.T) {
	t.Parallel()
	remote := `
  other:
    provider: openbao
    address: http://bao.example.com:8200
    auth: {method: token-file, tokenFile: /run/token}` + kvBody
	for name, test := range map[string]struct {
		bindings, profiles, code, check, status string
	}{
		"needed slot without binding": {"", environmentProfile, "E6001", "slots", "warning"},
		"unknown slot":                {apiBinding + "\n    other: main", environmentProfile, "E6001", "slots", "fail"},
		"inline value":                {"\n    api: {value: inline-credential}", environmentProfile, "E6001", "", ""},
		"unknown profile":             {"\n    api: missing", environmentProfile, "E6002", "profiles", "fail"},
		"invalid unbound profile":     {apiBinding, environmentProfile + "\n  other: {provider: unknown}", "E6002", "profiles", "fail"},
		"plain HTTP":                  {apiBinding, environmentProfile + remote, "E6002", "profiles", "fail"},
		"short lifetime": {apiBinding, environmentProfile + strings.NewReplacer("http:", "https:", "kv-v2", "dynamic").Replace(remote) +
			"\n    minimumLifetime: 119s", "E6002", "profiles", "fail"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := start(t, tofuSlot, apiBinding, environmentProfile)
			f.setBindings(test.bindings)
			f.setProfiles(test.profiles)
			f.forget()
			f.refused(test.code, 2, "plan")
			if f.engines() != "" {
				t.Errorf("started engines: %s", f.engines())
			}
			if test.check == "" {
				f.refused(test.code, 2, "doctor", "deployment")
				return
			}
			if got := f.run("doctor", "deployment").check("deployment.credential-" + test.check); got.Status != test.status || got.Code != "AINFRA-"+test.code {
				t.Errorf("doctor: %+v", got)
			}
		})
	}
}

func TestPublishedInvalidProfilesAreRefused(t *testing.T) {
	t.Parallel()
	fixtures, err := filepath.Glob("../../docs/specs/deployment-credentials/v2/fixtures/invalid/config-*.yaml")
	if err != nil || len(fixtures) == 0 {
		t.Fatal("no fixtures", err)
	}
	f := start(t, "", "", "")
	for _, path := range fixtures {
		f.write(f.path("config/ainfra/config.yaml"), f.read(path), 0o600)
		f.refused("E6002", 2, "plan")
	}
}

func TestProfilesFromUntrustedPlacesAreRefused(t *testing.T) {
	t.Parallel()
	f := start(t, tofuSlot, apiBinding, environmentProfile)
	f.forget()
	refused := func(name string, arguments ...string) {
		t.Helper()
		f.refused("E6003", 4, append([]string{"plan"}, arguments...)...)
		got := f.run(append([]string{"doctor", "deployment"}, arguments...)...).check("deployment.credential-configuration")
		if got.Status != "fail" || got.Code != "AINFRA-E6003" {
			t.Errorf("%s: doctor: %+v", name, got)
		}
	}
	configured := f.path("config/ainfra/config.yaml")
	if err := os.Chmod(configured, 0o620); err != nil {
		t.Fatal(err)
	}
	refused("file writable by the group")
	if err := os.Chmod(configured, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(filepath.Dir(configured), 0o770); err != nil {
		t.Fatal(err)
	}
	refused("directory writable by the group")
	if err := os.Chmod(filepath.Dir(configured), 0o700); err != nil {
		t.Fatal(err)
	}
	inside := filepath.Join(f.project, "operator.yaml")
	f.write(inside, configuration(environmentProfile), 0o600)
	refused("explicit file in the deployment", "--config", inside)
	inside = filepath.Join(f.template, "operator.yaml")
	f.write(inside, configuration(environmentProfile), 0o600)
	refused("explicit file in the template source", "--config", inside)
	if os.Geteuid() == 0 {
		if err := os.Chown(configured, 12345, 0); err != nil {
			t.Fatal(err)
		}
		refused("file of another user")
		if err := errors.Join(os.Chown(configured, 0, 0), os.Chown(filepath.Dir(configured), 12345, 0)); err != nil {
			t.Fatal(err)
		}
		refused("directory of another user")
		if err := os.Chown(filepath.Dir(configured), 0, 0); err != nil {
			t.Fatal(err)
		}
	}
	f.setProfiles(environmentProfile)
	f.write(filepath.Join(f.project, "ainfra.config.yaml"), configuration(environmentProfile), 0o600)
	refused("project configuration")
	rejected := f.run("doctor", "environment").Result.Effective.Rejected
	if len(rejected) != 1 || rejected[0].Key != "credentialProfiles" || rejected[0].Code != "AINFRA-E2107" {
		t.Errorf("rejected project settings: %+v", rejected)
	}
	if f.engines() != "" {
		t.Errorf("started engines: %s", f.engines())
	}
}

func TestUnsafeProfileFilesAreRefused(t *testing.T) {
	t.Parallel()
	f := start(t, tofuSlot, apiBinding, environmentProfile)
	server, profile := f.bao("", kvBody)
	storeSecret(server)
	f.setProfiles(profile)
	f.ok("plan")
	expect := func(code string, exit int) {
		t.Helper()
		f.refused(code, exit, "plan")
		if got := f.run("doctor", "deployment").check("deployment.credential-profiles"); got.Status != "fail" || got.Code != "AINFRA-"+code {
			t.Errorf("doctor: %+v", got)
		}
	}
	f.write(f.path("token"), "static-token", 0o604)
	expect("E6003", 4)
	f.write(f.path("token"), strings.Repeat("x", 64<<10+1), 0o600)
	expect("E6003", 4)
	_ = os.Remove(f.path("token"))
	expect("E6005", 1)
	if err := syscall.Mkfifo(f.path("token"), 0o600); err != nil {
		t.Fatal(err)
	}
	expect("E6003", 4)
	f.write(f.path("token"), "static-token", 0o600)
	if err := os.Chmod(f.path("ca.pem"), 0o664); err != nil {
		t.Fatal(err)
	}
	expect("E6003", 4)
}

func TestHigherLayerReplacesAProfileCompletely(t *testing.T) {
	t.Parallel()
	f := start(t, tofuSlot, apiBinding, "\n  main: {provider: sops, file: /missing, key: [token]}")
	explicit := f.path("explicit.yaml")
	f.write(explicit, configuration(environmentProfile), 0o600)
	f.ok("plan", "--config", explicit)
	// A partial profile must not inherit the missing fields.
	f.write(explicit, configuration("\n  main: {provider: sops, file: /other}"), 0o600)
	f.refused("E6002", 2, "plan", "--config", explicit)
}

func TestUnusableValuesAreRefused(t *testing.T) {
	t.Parallel()
	f := start(t, tofuSlot, apiBinding, environmentProfile)
	f.forget()
	for name, value := range map[string]string{"7 bytes": "1234567", "inner line break": "first-line\nsecond",
		"over 64 KiB": strings.Repeat("x", 64<<10+1)} {
		f.environment["OPERATOR_TOKEN"] = value
		if done := f.run("plan"); done.exit != 1 || done.codes() != "E6005" {
			t.Errorf("%s: exit=%d %s", name, done.exit, done.text)
		}
	}
	// A refused short value must not blank out unrelated text such as the code.
	f.environment["OPERATOR_TOKEN"] = "6005"
	f.refused("E6005", 1, "plan")
	f.requireNoPlanning()
	f.environment["OPERATOR_TOKEN"] = secret + "\n"
	f.plan()
	if f.children("API_TOKEN="+secret+"\n\n") != "" || f.children("API_TOKEN="+secret+"\n") == "" {
		t.Error("the trailing line break was not removed")
	}
}

func TestDeliveredFileIsPrivateAndTemporary(t *testing.T) {
	t.Parallel()
	slot := strings.Replace(tofuSlot, "{environment: API_TOKEN}", "{file: API_TOKEN_FILE}", 1)
	f := start(t, slot, apiBinding, environmentProfile)
	run := f.plan()
	delivered := f.read(f.path("control/delivered"))
	if strings.Count(delivered, "drwx------") != 2 || strings.Count(delivered, "-rw-------") != 2 ||
		strings.Count(delivered, "content="+secret) != 2 || !strings.Contains(delivered, f.path("runtime")) {
		t.Fatalf("delivered files:\n%s", delivered)
	}
	if f.children(secret) != "" {
		t.Error("file delivery also set the value")
	}
	f.requireNoDelivery()

	f.hook("apply", "exit 1")
	if failed := f.refused("E4002", 1, "apply", "--plan", run); failed.Result.ExecutionOutcome != "failed" {
		t.Errorf("outcome: %s", failed.text)
	}
	f.requireNoDelivery()

	// Interruption.
	f.hook("apply", `touch "$HOME/control/running"; trap 'exit 1' INT TERM; while :; do sleep 0.1; done`)
	running := func(run string) func(os.Signal) result {
		_ = os.Remove(f.path("control/running"))
		command := f.command("apply", "--plan", run, "--format", "json")
		output := f.path("control/output")
		file, err := os.Create(output)
		if err != nil {
			t.Fatal(err)
		}
		command.Stdout, command.Stderr = file, file
		if err := command.Start(); err != nil {
			t.Fatal(err)
		}
		f.await(f.path("control/running"))
		return func(signal os.Signal) result {
			t.Helper()
			if err := command.Process.Signal(signal); err != nil {
				t.Fatal(err)
			}
			_ = command.Wait()
			_ = file.Close()
			if signal == syscall.SIGKILL {
				return result{}
			}
			return f.decode(command, []byte(f.read(output)), "")
		}
	}
	for _, signal := range []os.Signal{os.Interrupt, syscall.SIGTERM} {
		stopped := running(f.plan())(signal)
		if stopped.exit != 6 || stopped.codes() != "E0006" || stopped.Result.ExecutionOutcome != "interrupted" {
			t.Errorf("%v: exit=%d %s", signal, stopped.exit, stopped.text)
		}
		f.requireNoDelivery()
	}

	// A killed process leaves its directory; a running one keeps its own.
	first, second := f.plan(), f.plan()
	running(first)(syscall.SIGKILL)
	_ = os.WriteFile(f.path("control/on-apply"), []byte(`touch "$HOME/control/running"; trap 'exit 1' INT TERM; while :; do sleep 0.1; done`), 0o600)
	leftovers := func() int {
		found, _ := filepath.Glob(f.path("runtime/ainfra-credentials/delivery-*"))
		return len(found)
	}
	for range 2 {
		if got := f.run("doctor", "environment").check("environment.credential-leftovers"); got.Status != "warning" ||
			got.Code != "AINFRA-E6009" || got.Reconciliation != "available" || leftovers() != 1 {
			t.Fatalf("doctor: %+v, directories: %d", got, leftovers())
		}
	}
	f.refused("E2002", 2, "doctor", "environment", "--reconcile", "--non-interactive")
	if leftovers() != 1 {
		t.Fatal("an unconfirmed reconciliation removed the directory")
	}
	if got := f.run("doctor", "environment", "--reconcile", "--non-interactive", "--yes").
		check("environment.credential-leftovers"); got.Status != "pass" || got.Reconciliation != "applied" || leftovers() != 0 {
		t.Fatalf("reconciliation: %+v, directories: %d", got, leftovers())
	}
	running(second)(syscall.SIGKILL)
	f.plan() // The next delivering command also cleans up.
	f.requireNoDelivery()
	stop := running(f.plan())
	if got := f.run("doctor", "environment").check("environment.credential-leftovers"); got.Status != "pass" {
		t.Errorf("doctor reports the directory of a running command: %+v", got)
	}
	f.ok("template", "lock")
	if leftovers() != 1 {
		t.Error("the directory of a running command disappeared")
	}
	stop(syscall.SIGTERM)
}

func (f *fixture) await(path string) {
	f.t.Helper()
	for range 200 {
		if _, err := os.Stat(path); err == nil {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	f.t.Fatalf("%s did not appear", path)
}

func TestFileDeliveryWithoutRuntimeDirectory(t *testing.T) {
	t.Parallel()
	slot := strings.Replace(tofuSlot, "{environment: API_TOKEN}", "{file: API_TOKEN_FILE}", 1)
	f := start(t, slot, apiBinding, environmentProfile)
	delete(f.environment, "XDG_RUNTIME_DIR")
	f.plan()
	if !strings.Contains(f.read(f.path("control/delivered")), filepath.Join(f.runs(), ".credentials")) {
		t.Errorf("delivered files:\n%s", f.read(f.path("control/delivered")))
	}
	f.requireNowhere()
}

func TestEncodedCredentialInEngineOutputIsRedacted(t *testing.T) {
	t.Parallel()
	slot := strings.Replace(tofuSlot, "[plan, apply, destroy]", "[output]", 1)
	f := start(t, slot, apiBinding, environmentProfile)
	f.environment["OPERATOR_TOKEN"] = "plain-credential-1"
	run := f.plan()
	f.ok("apply", "--plan", run)
	print := func(host, group string) {
		f.hook("output", `encoded="$(printf %s "$API_TOKEN" | base64)"
echo '{"ainfra_inventory":{"sensitive":false,"value":{"schema_version":"1","hosts":{"'`+host+`'":{"groups":["'`+group+`'"],"connection":{"type":"local"}}}}}}'
exit 0`)
	}
	print(`"/$encoded"`, `local`)
	requireAbsent(t, "diagnostic", f.refused("E4101", 1, "output", "--run", run).text, "plain-credential-1")
	print(`localhost`, `"$encoded"`)
	f.ok("output", "--run", run)
	f.requireNowhere("plain-credential-1")
}

func TestDeployWithTwoEngines(t *testing.T) {
	t.Parallel()
	f := start(t, tofuSlot+ansibleSlot, apiBinding+"\n    host: hosts", environmentProfile+`
  hosts:
    provider: environment
    variable: HOST_SOURCE`)
	f.environment["HOST_SOURCE"] = "configuration-token"
	run := f.plan()
	f.forget()
	delete(f.environment, "HOST_SOURCE")
	f.refused("E6005", 1, "deploy", "--plan", run)
	if f.engines() != "" {
		t.Errorf("started engines: %s", f.engines())
	}
	f.environment["HOST_SOURCE"] = "configuration-token"
	f.ok("deploy", "--plan", run)
	if f.engines() != "apply output configure configure" {
		t.Errorf("started engines: %s", f.engines())
	}
	f.requireNowhere("configuration-token")
}

func TestFailedConfigurationKeepsNoCredential(t *testing.T) {
	t.Parallel()
	f := start(t, ansibleSlot, "\n    host: main", environmentProfile)
	run := f.plan()
	f.write(f.path("control/fail-configure"), "", 0o600)
	if failed := f.run("deploy", "--plan", run); failed.OK || !strings.Contains(f.engines(), "configure") {
		t.Fatalf("result: %s", failed.text)
	}
	f.requireNowhere()
}

func TestDeploySourceFailsAfterApply(t *testing.T) {
	t.Parallel()
	f := start(t, ansibleSlot, "\n    host: main", environmentProfile)
	server, profile := f.bao("", kvBody)
	storeSecret(server)
	f.setProfiles(profile)
	run := f.plan()
	f.hook("output", `rm "$HOME/token"`)
	failed := f.refused("E6005", 1, "deploy", "--plan", run)
	stages := failed.Result.Stages
	if len(stages) != 3 || stages[2].Operation != "configure" || stages[2].Status != "failed" ||
		!failed.Result.Recovery.InspectionRequired || strings.Contains(f.engines(), "configure") {
		t.Fatalf("result: %s", failed.text)
	}
	if !strings.Contains(f.read(filepath.Join(f.runs(), run, "events.jsonl")), `"operation":"configure","state":"failed"`) {
		t.Error("the run does not record the failed stage")
	}
	// The stage did not start, so it can be repeated after the repair.
	f.write(f.path("token"), "static-token", 0o600)
	f.ok("inventory", "--run", run)
	f.ok("configure", "--run", run)
}

func TestOpenBaoKVLifecycle(t *testing.T) {
	t.Parallel()
	for _, auth := range []string{"", "jwt"} {
		t.Run("auth="+auth, func(t *testing.T) {
			t.Parallel()
			f := start(t, tofuSlot, apiBinding, environmentProfile)
			server, profile := f.bao(auth, kvBody)
			storeSecret(server)
			f.setProfiles(profile)
			// Obtained tokens must be gone while the engine runs.
			f.ok("deploy", "--plan", f.plan())
			f.ok("destroy", "--plan", f.plan("--destroy"))
			if got := f.children("API_TOKEN=" + secret); got != "plan show apply plan show apply" {
				t.Errorf("children with the credential: %s", got)
			}
			if got := server.Tokens(); len(got) != 1 || got[0] != "static-token" {
				t.Errorf("remaining tokens: %v", got)
			}
			if revoked, logins := server.Count("auth/token/revoke-self"), server.Count("auth/jwt/login"); revoked != logins ||
				(logins == 0) != (auth == "") {
				t.Errorf("logins=%d revoked=%d", logins, revoked)
			}
			f.requireNowhere("static-token", "header.payload.signature", "issued-token-1")
			f.forget()
			server.Change(func(s *baomock.Server) { s.Batch = true })
			if auth != "" {
				f.refused("E6005", 1, "plan")
				f.requireNoPlanning()
			}
		})
	}
}

func TestOpenBaoAuthorityChangeStopsApply(t *testing.T) {
	t.Parallel()
	f := start(t, tofuSlot, apiBinding, environmentProfile)
	server, profile := f.bao("jwt", kvBody)
	storeSecret(server)
	server.Change(func(s *baomock.Server) { s.PutKV("secret", "app/other", map[string]any{"token": secret}) })
	f.setProfiles(profile + strings.Replace(profile, "main:", "twin:", 1))
	run := f.plan()
	login := server.Login
	f.forget()
	for name, change := range map[string]func(){
		"profile":         func() { f.setBindings("\n    api: twin") },
		"provider":        func() { f.setProfiles(environmentProfile) },
		"role":            func() { f.setProfiles(strings.Replace(profile, "role: deployer", "role: admin", 1)) },
		"path":            func() { f.setProfiles(strings.Replace(profile, "app/token", "app/other", 1)) },
		"token policy":    func() { server.Change(func(s *baomock.Server) { s.Login.Policies = []string{"root"} }) },
		"identity policy": func() { server.Change(func(s *baomock.Server) { s.Login.IdentityPolicies = nil }) },
	} {
		change()
		if done := f.run("apply", "--plan", run); done.exit != 5 || (done.codes() != "E6006" && name != "profile") {
			t.Errorf("%s: exit=%d %s", name, done.exit, done.text)
		}
		f.setBindings(apiBinding)
		f.setProfiles(profile + strings.Replace(profile, "main:", "twin:", 1))
		server.Change(func(s *baomock.Server) { s.Login = login })
	}
	storeSecret(server)
	f.refused("E6006", 5, "apply", "--plan", run)
	if f.engines() != "" {
		t.Errorf("started engines: %s", f.engines())
	}

	f.setProfiles(profile + "\n    allowRotation: true")
	run = f.plan()
	storeSecret(server)
	server.Change(func(s *baomock.Server) { s.Login.Policies = []string{"root"} })
	f.refused("E6006", 5, "apply", "--plan", run)
	server.Change(func(s *baomock.Server) { s.Login = login })
	f.ok("apply", "--plan", run)

	server.Change(func(s *baomock.Server) { s.Login.EntityID = "" })
	run = f.plan()
	storeSecret(server)
	f.refused("E6006", 5, "apply", "--plan", run)
}

func TestOpenBaoFailuresLeaveThePlanUsable(t *testing.T) {
	t.Parallel()
	f := start(t, tofuSlot, apiBinding, environmentProfile)
	server, profile := f.bao("jwt", kvBody)
	storeSecret(server)
	f.setProfiles(profile)
	run := f.plan()
	f.forget()
	authority := f.read(f.path("ca.pem"))
	for name, change := range map[string]func(){
		"untrusted certificate": func() {
			f.setProfiles(strings.Replace(profile, "caFile: "+f.path("ca.pem"), "caFile: /etc/ssl/certs/ca-certificates.crt", 1))
		},
		"redirect": func() {
			server.Change(func(s *baomock.Server) { s.Fail = func(baomock.Request) int { return 307 } })
		},
		"server error": func() {
			server.Change(func(s *baomock.Server) { s.Fail = func(baomock.Request) int { return 503 } })
		},
		"missing field": func() { f.setProfiles(strings.Replace(profile, "field: token", "field: absent", 1)) },
		"number field":  func() { f.setProfiles(strings.Replace(profile, "field: token", "field: count", 1)) },
		"failed revocation": func() {
			server.Change(func(s *baomock.Server) {
				s.Fail = func(r baomock.Request) int {
					if strings.HasSuffix(r.Path, "revoke-self") {
						return 500
					}
					return 0
				}
			})
		},
	} {
		change()
		want := "E6005"
		if name == "failed revocation" {
			want = "E6008"
		}
		if done := f.run("apply", "--plan", run); done.exit != 1 || done.codes() != want {
			t.Errorf("%s: exit=%d %s", name, done.exit, done.text)
		}
		f.write(f.path("ca.pem"), authority, 0o644)
		f.setProfiles(profile)
		server.Change(func(s *baomock.Server) { s.Fail = nil })
	}
	if f.engines() != "" {
		t.Errorf("started engines: %s", f.engines())
	}
	f.ok("apply", "--plan", run)
	for _, request := range server.Requests() {
		if request.Path == "" {
			t.Error("a redirect was followed")
		}
	}
}

package app_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/projectious-work/ainfra/internal/app"
	"github.com/projectious-work/ainfra/internal/reconcile"
)

func TestDoctorDeploymentReportsValidatedContract(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	write(t, filepath.Join(root, "terraform.tfvars"), "opaque native bytes")
	write(t, filepath.Join(root, "ainfra.yaml"), `apiVersion: ainfra.projectious.work/v1
kind: Deployment
metadata:
  name: example
spec:
  template:
    source: local:../template
  inputs:
    tofu:
      variableFiles: [terraform.tfvars]
`)
	response, err := app.DoctorDeployment(t.Context(),
		app.DoctorDeploymentRequest{Target: root},
		app.DoctorEnvironmentOptions{
			GOOS: "linux", GOARCH: "arm64", WorkingDirectory: t.TempDir(),
			HomeDirectory: t.TempDir(), CacheDirectory: "/cache", RunDirectory: "/runs",
			Environment: map[string]string{},
		},
	)
	if err != nil {
		t.Fatalf("doctor deployment: %v", err)
	}
	if response.Result.Scope != "deployment" || response.Result.Summary.Pass != 3 ||
		response.Result.Summary.Warning != 1 || response.Result.Summary.Fail != 1 ||
		response.Result.Summary.Skip != 8 || len(response.Result.Findings) != 13 ||
		response.Result.EffectiveConfiguration != nil {
		t.Fatalf("unexpected response: %#v", response)
	}
}

func TestDoctorDeploymentRejectsSelectorConflictBeforeLoading(t *testing.T) {
	t.Parallel()
	_, err := app.DoctorDeployment(t.Context(),
		app.DoctorDeploymentRequest{Target: "/target", ProjectPath: "/project"},
		app.DoctorEnvironmentOptions{Environment: map[string]string{}},
	)
	if err == nil {
		t.Fatal("conflicting selectors unexpectedly accepted")
	}
}

func TestDoctorDeploymentRejectsInvalidNativePointer(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "ainfra.yaml"), []byte(`apiVersion: ainfra.projectious.work/v1
kind: Deployment
metadata:
  name: example
spec:
  template:
    source: local:../template
  inputs:
    tofu:
      variableFiles: [../outside.tfvars]
`), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := app.DoctorDeployment(t.Context(),
		app.DoctorDeploymentRequest{Target: root},
		app.DoctorEnvironmentOptions{
			GOOS: "linux", GOARCH: "arm64", WorkingDirectory: t.TempDir(),
			HomeDirectory: t.TempDir(), CacheDirectory: "/cache", RunDirectory: "/runs",
			Environment: map[string]string{},
		},
	)
	if err == nil {
		t.Fatal("traversing native pointer unexpectedly accepted")
	}
}

func TestDoctorDeploymentPlansAndAppliesRuntimeRepair(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	write(t, filepath.Join(root, "ainfra.yaml"), `apiVersion: ainfra.projectious.work/v1
kind: Deployment
metadata:
  name: repair-example
spec:
  template:
    source: local:../template
`)
	options := app.DoctorEnvironmentOptions{
		GOOS: "linux", GOARCH: "arm64", WorkingDirectory: root,
		HomeDirectory: t.TempDir(), CacheDirectory: "/cache", RunDirectory: "/runs",
		Environment: map[string]string{},
	}
	planned, err := app.DoctorDeployment(t.Context(),
		app.DoctorDeploymentRequest{Target: root, Reconcile: true}, options,
	)
	if err != nil || len(planned.ReconciliationPlan) != 1 ||
		planned.Result.Summary.Warning != 1 {
		t.Fatalf("planned=%#v err=%v", planned, err)
	}
	applied, err := app.DoctorDeployment(t.Context(),
		app.DoctorDeploymentRequest{
			Target: root, Reconcile: true, ApplyReconciliation: true,
		}, options,
	)
	if err != nil || len(applied.ReconciliationPlan) != 0 ||
		applied.Result.Summary.Warning != 0 || applied.Result.Summary.Pass != 4 ||
		applied.Result.Summary.Fail != 1 || applied.Result.Summary.Skip != 8 {
		t.Fatalf("applied=%#v err=%v", applied, err)
	}
	information, err := os.Stat(filepath.Join(root, ".ainfra"))
	if err != nil || information.Mode().Perm() != 0o700 {
		t.Fatalf("runtime information=%#v err=%v", information, err)
	}
	foundApplied := false
	for _, finding := range applied.Result.Findings {
		if finding.Check == "deployment.runtime-permissions" &&
			finding.Reconciliation == "applied" {
			foundApplied = true
		}
	}
	if !foundApplied {
		t.Fatalf("missing applied reconciliation: %#v", applied.Result.Findings)
	}
}

func TestDoctorDeploymentVerifiesLocalLockAndCache(t *testing.T) {
	t.Parallel()
	repository := t.TempDir()
	mustMkdir(t, filepath.Join(repository, ".git"))
	deployment := filepath.Join(repository, "deployment")
	templateRoot := filepath.Join(repository, "base")
	mustMkdir(t, deployment)
	write(t, filepath.Join(deployment, "ainfra.yaml"), `apiVersion: ainfra.projectious.work/v1
kind: Deployment
metadata:
  name: verified
spec:
  template:
    source: local:../base
`)
	writeLocalTemplate(t, templateRoot)
	cacheRoot := t.TempDir()
	if _, err := app.TemplateLock(t.Context(), app.TemplateLockRequest{Target: deployment}, app.TemplateLockOptions{
		WorkingDirectory: repository, CacheDirectory: cacheRoot,
		Environment: map[string]string{},
	}); err != nil {
		t.Fatal(err)
	}
	response, err := app.DoctorDeployment(t.Context(),
		app.DoctorDeploymentRequest{Target: deployment},
		app.DoctorEnvironmentOptions{
			WorkingDirectory: repository, HomeDirectory: t.TempDir(),
			CacheDirectory: cacheRoot, RunDirectory: filepath.Join(t.TempDir(), "runs"),
			Environment: map[string]string{},
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	if response.Result.Summary.Fail != 0 || response.Result.Summary.Skip != 4 ||
		response.Result.Summary.Pass != 8 || response.Result.Summary.Warning != 1 {
		t.Fatalf("unexpected verified report: %#v", response.Result)
	}
	all, err := app.DoctorAll(t.Context(), app.DoctorAllRequest{Target: deployment}, app.DoctorEnvironmentOptions{
		GOOS: "linux", GOARCH: "arm64", WorkingDirectory: repository,
		HomeDirectory: t.TempDir(), CacheDirectory: cacheRoot,
		RunDirectory: filepath.Join(t.TempDir(), "runs"), Environment: map[string]string{},
	})
	if err != nil {
		t.Fatal(err)
	}
	foundTemplate := false
	for _, finding := range all.Result.Findings {
		if finding.Check == "template.identity" && finding.Status == "pass" {
			foundTemplate = true
		}
	}
	if !foundTemplate {
		t.Fatalf("doctor all did not validate locked template: %#v", all.Result.Findings)
	}
	writeTestFile(t, filepath.Join(templateRoot, "drift.txt"), "changed\n")
	drifted, err := app.DoctorDeployment(t.Context(),
		app.DoctorDeploymentRequest{Target: deployment},
		app.DoctorEnvironmentOptions{
			WorkingDirectory: repository, HomeDirectory: t.TempDir(),
			CacheDirectory: cacheRoot, RunDirectory: filepath.Join(t.TempDir(), "runs"),
			Environment: map[string]string{},
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	foundDrift := false
	for _, finding := range drifted.Result.Findings {
		if finding.Check == "template.source-content" && finding.Status == "fail" {
			foundDrift = true
		}
	}
	if !foundDrift {
		t.Fatalf("local source drift was not reported: %#v", drifted.Result.Findings)
	}
}

func TestDoctorDeploymentRetainsFailedReconciliationEvidence(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	write(t, filepath.Join(root, "ainfra.yaml"), `apiVersion: ainfra.projectious.work/v1
kind: Deployment
metadata:
  name: failed-repair
spec:
  template:
    source: local:../template
`)
	planner := reconcile.Planner{ApplyAction: func(reconcile.Action) error {
		return os.ErrPermission
	}}
	response, err := app.DoctorDeployment(t.Context(),
		app.DoctorDeploymentRequest{
			Target: root, Reconcile: true, ApplyReconciliation: true,
		},
		app.DoctorEnvironmentOptions{
			GOOS: "linux", GOARCH: "arm64", WorkingDirectory: root,
			HomeDirectory: t.TempDir(), CacheDirectory: "/cache", RunDirectory: "/runs",
			Environment: map[string]string{}, ReconcilePlanner: &planner,
		},
	)
	if err != nil {
		t.Fatalf("doctor deployment: %v", err)
	}
	found := false
	for _, finding := range response.Result.Findings {
		if finding.Check == "deployment.runtime-permissions" {
			found = finding.Reconciliation == "still_failing" &&
				finding.Evidence != "" && finding.Status == "warning"
		}
	}
	if !found || len(response.ReconciliationPlan) != 1 {
		t.Fatalf("failed evidence not retained: %#v", response)
	}
}

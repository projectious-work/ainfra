package credential

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
)

// Finding is one diagnostic result. It never contains a field of a profile.
type Finding struct {
	Check, Code, Status, Message, Next string
}

// Inspection holds the facts that the deployment checks examine.
type Inspection struct {
	// Locked reports whether the slots come from a verified locked template.
	Locked       bool
	Slots        []Slot
	SlotsFailure error
	Bindings     map[string]string
	Profiles     map[string]Profile
	// Configured reports whether any configuration file contains profiles.
	Configured      bool
	ProfilesFailure error
	SourceFailure   error
	SOPSPath        string
	Parent          []string
}

// Inspect performs the deployment checks without acquiring a value.
func Inspect(ctx context.Context, inspection Inspection) []Finding {
	return []Finding{inspection.slots(), inspection.profiles(),
		inspection.configuration(), inspection.executables(ctx)}
}

func finding(check, code, status, message string) Finding {
	result := Finding{Check: "deployment.credential-" + check, Code: code, Status: status, Message: message}
	if status == "fail" || status == "warning" {
		result.Next = nextAction(code)
	}
	return result
}

func failed(check, code string, err error) Finding {
	if failures, _ := Failures(err); len(failures) > 0 {
		return finding(check, failures[0].Code, "fail", failures[0].Message)
	}
	return finding(check, code, "fail", err.Error())
}

func (inspection Inspection) slots() Finding {
	const check = "slots"
	if inspection.SlotsFailure != nil {
		return failed(check, CodeContract, inspection.SlotsFailure)
	}
	if !inspection.Locked {
		return finding(check, CodeContract, "skip", "credential slots are unavailable until the template is locked")
	}
	if len(inspection.Slots) == 0 && len(inspection.Bindings) == 0 {
		return finding(check, CodeContract, "skip", "the template declares no credential slot")
	}
	if _, err := New(inspection.Slots, inspection.Bindings, inspection.Profiles, Host{}); err != nil {
		return failed(check, CodeContract, err)
	}
	var unbound []string
	for _, slot := range inspection.Slots {
		if _, bound := inspection.Bindings[slot.Name]; !bound {
			unbound = append(unbound, slot.Name)
		}
	}
	if len(unbound) > 0 {
		return finding(check, CodeContract, "warning",
			"credential slots without a binding: "+strings.Join(unbound, ", "))
	}
	return finding(check, CodeContract, "pass", "every credential slot has a binding")
}

func (inspection Inspection) bound() []string {
	var names []string
	for _, slot := range sortedNames(inspection.Bindings) {
		if name := inspection.Bindings[slot]; !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	return names
}

func (inspection Inspection) profiles() Finding {
	const check = "profiles"
	names := inspection.bound()
	if !inspection.Configured && len(names) == 0 {
		return finding(check, CodeProfile, "skip", "no credential profile is configured or bound")
	}
	if inspection.ProfilesFailure != nil {
		return failed(check, CodeProfile, inspection.ProfilesFailure)
	}
	var unset []string
	for _, name := range names {
		profile, known := inspection.Profiles[name]
		if !known {
			return finding(check, CodeProfile, "fail", fmt.Sprintf("the credential profile %q does not exist", name))
		}
		if err := profile.checkFiles(name); err != nil {
			return failed(check, CodeUntrusted, err)
		}
		if profile.Provider == ProviderEnvironment && lookupVariable(inspection.Parent, profile.Variable) == "" {
			unset = append(unset, name)
		}
	}
	if len(unset) > 0 {
		return finding(check, CodeAcquisition, "warning",
			"the variable of these credential profiles is not set: "+strings.Join(unset, ", "))
	}
	return finding(check, CodeProfile, "pass", "every bound credential profile is valid")
}

// checkFiles opens every file of a profile without reading it.
func (profile Profile) checkFiles(name string) error {
	for _, candidate := range []struct {
		path    string
		limit   int64
		private bool
	}{
		{profile.File, maximumSOPSFile, false},
		{profile.CAFile, maximumCAFile, false},
		{profile.Auth.TokenFile, maximumTokenFile, true},
		{profile.Auth.JWTFile, maximumTokenFile, false},
	} {
		if candidate.path == "" {
			continue
		}
		file, err := openFile(candidate.path, candidate.limit, candidate.private)
		if err != nil {
			return fileFailure(name, err)
		}
		if err := file.Close(); err != nil {
			return fileFailure(name, errors.Join(errFileUnavailable, err))
		}
	}
	return nil
}

func (inspection Inspection) configuration() Finding {
	const check = "configuration"
	switch {
	case inspection.SourceFailure != nil:
		return failed(check, CodeUntrusted, inspection.SourceFailure)
	case !inspection.Configured:
		return finding(check, CodeUntrusted, "skip", "no configuration file contains credential profiles")
	default:
		return finding(check, CodeUntrusted, "pass", "credential profiles come from a trusted place")
	}
}

func (inspection Inspection) executables(ctx context.Context) Finding {
	const check = "executables"
	needed := slices.ContainsFunc(inspection.bound(), func(name string) bool {
		return inspection.Profiles[name].Provider == ProviderSOPS
	})
	if !needed {
		return finding(check, CodeExecutable, "skip", "no bound credential profile needs sops")
	}
	tool, err := findSOPS(ctx, inspection.SOPSPath, inspection.Parent)
	if err != nil {
		return failed(check, CodeExecutable, err)
	}
	return finding(check, CodeExecutable, "pass", "sops "+tool.version+" is available")
}

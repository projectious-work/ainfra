package project

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/projectious-work/ainfra/internal/credential"
	documentfile "github.com/projectious-work/ainfra/internal/document"
	"github.com/projectious-work/ainfra/internal/security"
	"github.com/projectious-work/ainfra/internal/source"
	"go.yaml.in/yaml/v3"
)

const documentAPIVersion = "ainfra.projectious.work/v1"

var deploymentNamePattern = regexp.MustCompile(`^[a-z][a-z0-9-]{1,62}$`)

// Deployment is an immutable, validated view of an ainfra deployment.
type Deployment struct {
	Target   Target
	Metadata Metadata
	Template TemplateReference
	Inputs   Inputs
	SSH      SSH
	// CredentialBindings maps a slot of the template to a profile name.
	CredentialBindings map[string]string
}

// Metadata identifies a deployment without containing engine variables.
type Metadata struct {
	Name        string
	Description string
}

// TemplateReference points to a template without resolving or acquiring it.
type TemplateReference struct {
	Source string
	Ref    string
}

// Inputs retains ordered pointers to opaque native engine input files.
type Inputs struct {
	TofuVariableFiles      []string
	TofuBackendConfigFiles []string
	AnsibleVariableFiles   []string
}

// SSH retains the optional contained known-hosts path.
type SSH struct {
	KnownHosts string
}

type manifestDocument struct {
	APIVersion string           `yaml:"apiVersion"`
	Kind       string           `yaml:"kind"`
	Metadata   manifestMetadata `yaml:"metadata"`
	Spec       manifestSpec     `yaml:"spec"`
}

type manifestMetadata struct {
	Name        string `yaml:"name"`
	Description string `yaml:"description,omitempty"`
}

type manifestSpec struct {
	Template manifestTemplate `yaml:"template"`
	Inputs   manifestInputs   `yaml:"inputs,omitempty"`
	SSH      manifestSSH      `yaml:"ssh,omitempty"`

	CredentialBindings yaml.Node `yaml:"credentialBindings,omitempty"`
}

type manifestTemplate struct {
	Source string `yaml:"source"`
	Ref    string `yaml:"ref,omitempty"`
}

type manifestInputs struct {
	Tofu    manifestTofu    `yaml:"tofu,omitempty"`
	Ansible manifestAnsible `yaml:"ansible,omitempty"`
}

type manifestTofu struct {
	VariableFiles      []string `yaml:"variableFiles,omitempty"`
	BackendConfigFiles []string `yaml:"backendConfigFiles,omitempty"`
}

type manifestAnsible struct {
	VariableFiles []string `yaml:"variableFiles,omitempty"`
}

type manifestSSH struct {
	KnownHosts string `yaml:"knownHosts,omitempty"`
}

// ReadManifest returns the bytes of the manifest of a resolved deployment.
func ReadManifest(target Target) ([]byte, error) {
	contents, err := os.ReadFile(target.ManifestPath)
	if err != nil {
		return nil, fmt.Errorf("read deployment manifest: %w", err)
	}
	return contents, nil
}

// Load resolves a target and strictly validates its ainfra-owned manifest and
// every declared native-file pointer. Native file contents remain unread.
func Load(options ResolveOptions) (Deployment, error) {
	target, err := Resolve(options)
	if err != nil {
		return Deployment{}, err
	}
	contents, err := ReadManifest(target)
	if err != nil {
		return Deployment{}, err
	}
	var document manifestDocument
	file, err := documentfile.Decode(target.ManifestPath, "deployment manifest", contents, &document)
	if err != nil {
		return Deployment{}, err
	}
	parsedSource, err := validateManifest(target, document, file)
	if err != nil {
		return Deployment{}, err
	}
	bindings, err := credential.ParseBindings(&document.Spec.CredentialBindings)
	if err != nil {
		return Deployment{}, file.At("spec.credentialBindings", err)
	}
	return Deployment{
		CredentialBindings: bindings,
		Target:             target,
		Metadata: Metadata{
			Name: document.Metadata.Name, Description: document.Metadata.Description,
		},
		Template: TemplateReference{
			Source: parsedSource.Canonical, Ref: parsedSource.RequestedRef,
		},
		Inputs: Inputs{
			TofuVariableFiles:      clone(document.Spec.Inputs.Tofu.VariableFiles),
			TofuBackendConfigFiles: clone(document.Spec.Inputs.Tofu.BackendConfigFiles),
			AnsibleVariableFiles:   clone(document.Spec.Inputs.Ansible.VariableFiles),
		},
		SSH: SSH{KnownHosts: document.Spec.SSH.KnownHosts},
	}, nil
}

func validateManifest(target Target, document manifestDocument, file documentfile.File) (source.Reference, error) {
	if document.APIVersion != documentAPIVersion {
		return source.Reference{}, file.At("apiVersion",
			fmt.Errorf("unsupported deployment apiVersion %q", document.APIVersion))
	}
	if document.Kind != "Deployment" {
		return source.Reference{}, file.At("kind", fmt.Errorf("deployment kind must be %q", "Deployment"))
	}
	if !deploymentNamePattern.MatchString(document.Metadata.Name) {
		return source.Reference{}, file.At("metadata.name",
			fmt.Errorf("invalid deployment metadata.name %q", document.Metadata.Name))
	}
	if document.Metadata.Description != "" &&
		strings.TrimSpace(document.Metadata.Description) == "" {
		return source.Reference{}, file.At("metadata.description",
			errors.New("deployment metadata.description must not be blank"))
	}
	parsedSource, err := source.Parse(
		document.Spec.Template.Source, document.Spec.Template.Ref,
	)
	if err != nil {
		reference, field := document.Spec.Template, "spec.template.source"
		if (strings.HasPrefix(reference.Source, "git::") && strings.TrimSpace(reference.Ref) == "") ||
			(strings.HasPrefix(reference.Source, "local:") && reference.Ref != "") {
			field = "spec.template.ref"
		}
		return source.Reference{}, file.At(field, fmt.Errorf("validate deployment spec.template.source: %w", err))
	}
	groups := []struct {
		name  string
		paths []string
	}{
		{name: "spec.inputs.tofu.variableFiles", paths: document.Spec.Inputs.Tofu.VariableFiles},
		{name: "spec.inputs.tofu.backendConfigFiles", paths: document.Spec.Inputs.Tofu.BackendConfigFiles},
		{name: "spec.inputs.ansible.variableFiles", paths: document.Spec.Inputs.Ansible.VariableFiles},
	}
	for _, group := range groups {
		if err := validateNativePaths(target.Root, group.name, group.paths, file); err != nil {
			return source.Reference{}, err
		}
	}
	if document.Spec.SSH.KnownHosts != "" {
		if err := validateRelativeFile(target.Root, "spec.ssh.knownHosts", document.Spec.SSH.KnownHosts); err != nil {
			return source.Reference{}, file.At("spec.ssh.knownHosts", err)
		}
	}
	return parsedSource, nil
}

func validateNativePaths(root, field string, paths []string, file documentfile.File) error {
	seen := make(map[string]struct{}, len(paths))
	for index, path := range paths {
		position := fmt.Sprintf("%s.%d", field, index)
		if _, exists := seen[path]; exists {
			return file.At(position, fmt.Errorf("%s contains duplicate path %q", field, path))
		}
		seen[path] = struct{}{}
		if err := validateRelativeFile(root, field, path); err != nil {
			return file.At(position, err)
		}
	}
	return nil
}

func validateRelativeFile(root, field, path string) error {
	if path == "" || filepath.IsAbs(path) {
		return fmt.Errorf("%s path %q must be non-empty and relative", field, path)
	}
	clean := filepath.Clean(path)
	if clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return fmt.Errorf("%s path %q escapes the deployment root", field, path)
	}
	resolved, err := security.ResolveContained(root, path)
	if err != nil {
		return fmt.Errorf("validate %s path %q: %w", field, path, err)
	}
	if err := security.RequireRegular(resolved); err != nil {
		return fmt.Errorf("validate %s path %q: %w", field, path, err)
	}
	return nil
}

func clone(values []string) []string {
	return append([]string(nil), values...)
}

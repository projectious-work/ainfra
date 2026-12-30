// Package contracts embeds the published ainfra contracts shipped with the
// binary. Callers can read only the explicitly registered schema names.
package contracts

import "embed"

//go:embed schemas/*.json
var files embed.FS

// CredentialCapabilities is the published description of the credential
// sources and deliveries that this version supports.
//
//go:embed credential-capabilities.json
var CredentialCapabilities string

// SchemaCatalog names the files that belong to each schema of the bundle.
//
//go:embed schema-catalog.json
var SchemaCatalog string

// SchemaCatalogName is the name of the catalog in an exported bundle.
const SchemaCatalogName = "catalog.json"

var schemaNames = []string{
	"ainfra.schema.json",
	"catalog-envelope.schema.json",
	"catalog-policy.schema.json",
	"catalog-source.schema.json",
	"catalog.schema.json",
	"config.schema.json",
	"deployment-provenance.schema.json",
	"engine-evidence-profile.schema.json",
	"lock.schema.json",
	"machine-output.schema.json",
	"operational-evidence.schema.json",
	"plan-record.schema.json",
	"policy-decision.schema.json",
	"policy-evidence.schema.json",
	"policy-input.schema.json",
	"provenance-envelope.schema.json",
	"run-record.schema.json",
	"standard-output.schema.json",
	"target-description.schema.json",
	"target-policy.schema.json",
	"template-manifest.schema.json",
}

// Schemas returns the closed set of published v1 JSON schema names.
func Schemas() []string { return append([]string(nil), schemaNames...) }

// Schema returns one embedded published schema. Unknown names are refused.
func Schema(name string) ([]byte, bool) {
	known := false
	for _, candidate := range schemaNames {
		if name == candidate {
			known = true
			break
		}
	}
	if !known {
		return nil, false
	}
	contents, err := files.ReadFile("schemas/" + name)
	if err != nil {
		return nil, false
	}
	return contents, true
}

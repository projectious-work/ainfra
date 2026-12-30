package app

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"

	"github.com/projectious-work/ainfra/internal/contracts"
	"github.com/projectious-work/ainfra/internal/output"
	runstate "github.com/projectious-work/ainfra/internal/run"
)

// ExportSchemas writes the embedded schemas and their catalog into a new
// directory. The directory appears complete or not at all.
func ExportSchemas(directory string) (result output.SchemaExport, err error) {
	destination, err := filepath.Abs(directory)
	if err != nil {
		return output.SchemaExport{}, fmt.Errorf("resolve the destination: %w", err)
	}
	if _, err := os.Lstat(destination); err == nil {
		return output.SchemaExport{}, fmt.Errorf("the destination %s already exists", destination)
	} else if !errors.Is(err, os.ErrNotExist) {
		return output.SchemaExport{}, fmt.Errorf("inspect the destination: %w", err)
	}
	staging, err := os.MkdirTemp(filepath.Dir(destination), ".ainfra-schemas-")
	if err != nil {
		return output.SchemaExport{}, fmt.Errorf("the parent of %s is not a writable directory", destination)
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, os.RemoveAll(staging))
		}
	}()
	result = output.SchemaExport{Directory: destination}
	names := append(contracts.Schemas(), contracts.SchemaCatalogName)
	sort.Strings(names)
	for _, name := range names {
		contents, known := contracts.Schema(name)
		if name == contracts.SchemaCatalogName {
			contents, known = []byte(contracts.SchemaCatalog), true
		}
		if !known {
			return output.SchemaExport{}, fmt.Errorf("schema %s is not embedded", name)
		}
		if err := runstate.WritePrivateFile(staging, name, contents); err != nil {
			return output.SchemaExport{}, fmt.Errorf("write %s: %w", name, err)
		}
		digest := sha256.Sum256(contents)
		result.Files = append(result.Files, output.SchemaFile{Name: name,
			Digest: "sha256:" + hex.EncodeToString(digest[:])})
	}
	if err := os.Rename(staging, destination); err != nil {
		return output.SchemaExport{}, fmt.Errorf("create the destination: %w", err)
	}
	return result, nil
}

package internal

import (
	"cmp"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strings"
	"text/tabwriter"
	"time"
)

// IInventoryClient is what `inco packages list` and `inco artifacts list` need
// from the tenant. Every call is a read.
type IInventoryClient interface {
	RequestToken() error
	ListPackages() ([]Package, error)
	ListPackageArtifacts(packageID string, kind ArtifactType) ([]PackageArtifact, error)
}

var _ IInventoryClient = (*BTPClient)(nil)

// splitValues splits flag values on commas, trims them, drops empty values
// and keeps the first occurrence of each value, in input order.
func splitValues(values []string) []string {
	out := []string{}
	seen := map[string]bool{}
	for _, value := range values {
		for part := range strings.SplitSeq(value, ",") {
			part = strings.TrimSpace(part)
			if part == "" || seen[part] {
				continue
			}
			seen[part] = true
			out = append(out, part)
		}
	}
	return out
}

// ParsePackageIDs reads the values of --packages. An empty result means every
// package of the tenant.
func ParsePackageIDs(values []string) []string {
	return splitValues(values)
}

// ParseArtifactTypes reads the values of --type. No value means every type.
// An unsupported value is an error that names it and the supported types.
func ParseArtifactTypes(values []string) ([]ArtifactType, error) {
	parts := splitValues(values)
	if len(parts) == 0 {
		return ArtifactTypes(), nil
	}
	kinds := make([]ArtifactType, 0, len(parts))
	for _, part := range parts {
		kind := ArtifactType(part)
		if kind.rank() < 0 {
			supported := make([]string, 0, len(artifactTypes))
			for _, t := range ArtifactTypes() {
				supported = append(supported, string(t))
			}
			return nil, fmt.Errorf("%w %q: supported types are %s", ErrUnknownArtifactType, part, strings.Join(supported, ", "))
		}
		kinds = append(kinds, kind)
	}
	return kinds, nil
}

// ListInventoryPackages authenticates, then returns every package of the
// tenant sorted by ID.
func ListInventoryPackages(client IInventoryClient) ([]Package, error) {
	if err := client.RequestToken(); err != nil {
		return nil, err
	}
	packages, err := client.ListPackages()
	if err != nil {
		return nil, err
	}
	sorted := append([]Package{}, packages...)
	slices.SortStableFunc(sorted, func(a, b Package) int { return cmp.Compare(a.ID, b.ID) })
	return sorted, nil
}

// ListInventoryArtifacts authenticates, then returns the artifacts of kinds
// held by packageIDs (every package of the tenant when empty), sorted by
// package, type, then ID. No kind means every type. The first failed request
// fails the whole listing.
func ListInventoryArtifacts(client IInventoryClient, packageIDs []string, kinds []ArtifactType) ([]PackageArtifact, error) {
	if len(kinds) == 0 {
		kinds = ArtifactTypes()
	}
	if err := client.RequestToken(); err != nil {
		return nil, err
	}
	if len(packageIDs) == 0 {
		packages, err := client.ListPackages()
		if err != nil {
			return nil, err
		}
		for _, p := range packages {
			packageIDs = append(packageIDs, p.ID)
		}
	}
	artifacts := []PackageArtifact{}
	for _, packageID := range packageIDs {
		for _, kind := range kinds {
			found, err := client.ListPackageArtifacts(packageID, kind)
			if err != nil {
				return nil, fmt.Errorf("listing package %s, type %s: %w", packageID, kind, err)
			}
			artifacts = append(artifacts, found...)
		}
	}
	slices.SortStableFunc(artifacts, func(a, b PackageArtifact) int {
		return cmp.Or(
			cmp.Compare(a.PackageID, b.PackageID),
			cmp.Compare(a.Type.rank(), b.Type.rank()),
			cmp.Compare(a.ID, b.ID),
		)
	})
	return artifacts, nil
}

// packageJSON and artifactJSON are the JSON contract of the inventory
// commands, kept apart from the OData field names.
type packageJSON struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Version  string `json:"version"`
	Modified string `json:"modified"`
}

type artifactJSON struct {
	PackageID string `json:"packageId"`
	Type      string `json:"type"`
	ID        string `json:"id"`
	Name      string `json:"name"`
	Version   string `json:"version"`
}

// RenderPackages writes packages as a table (ID, NAME, VERSION, MODIFIED as a
// UTC date) or, with asJSON, as one compact JSON array.
func RenderPackages(packages []Package, w io.Writer, asJSON bool) error {
	if asJSON {
		out := make([]packageJSON, 0, len(packages))
		for _, p := range packages {
			modified := ""
			if !p.Modified.IsZero() {
				modified = p.Modified.UTC().Format(time.RFC3339)
			}
			out = append(out, packageJSON{ID: p.ID, Name: p.Name, Version: p.Version, Modified: modified})
		}
		return writeJSON(w, out)
	}
	rows := make([][]string, 0, len(packages))
	for _, p := range packages {
		modified := ""
		if !p.Modified.IsZero() {
			modified = p.Modified.UTC().Format(time.DateOnly)
		}
		rows = append(rows, []string{p.ID, p.Name, p.Version, modified})
	}
	return writeTable(w, []string{"ID", "NAME", "VERSION", "MODIFIED"}, rows)
}

// RenderArtifacts writes artifacts as a table (PACKAGE, TYPE, ID, NAME,
// VERSION) or, with asJSON, as one compact JSON array.
func RenderArtifacts(artifacts []PackageArtifact, w io.Writer, asJSON bool) error {
	if asJSON {
		out := make([]artifactJSON, 0, len(artifacts))
		for _, a := range artifacts {
			out = append(out, artifactJSON{PackageID: a.PackageID, Type: string(a.Type), ID: a.ID, Name: a.Name, Version: a.Version})
		}
		return writeJSON(w, out)
	}
	rows := make([][]string, 0, len(artifacts))
	for _, a := range artifacts {
		rows = append(rows, []string{a.PackageID, string(a.Type), a.ID, a.Name, a.Version})
	}
	return writeTable(w, []string{"PACKAGE", "TYPE", "ID", "NAME", "VERSION"}, rows)
}

// writeJSON writes value as JSON indented with two spaces, for people and
// scripts alike.
func writeJSON(w io.Writer, value any) error {
	encoder := json.NewEncoder(w)
	encoder.SetEscapeHTML(false)
	encoder.SetIndent("", "  ")
	return encoder.Encode(value)
}

// cellReplacer keeps every row on one line and every cell in its column.
var cellReplacer = strings.NewReplacer("\t", " ", "\r", " ", "\n", " ")

func writeTable(w io.Writer, header []string, rows [][]string) error {
	tw := tabwriter.NewWriter(w, 0, 0, 3, ' ', 0)
	for _, row := range append([][]string{header}, rows...) {
		cells := make([]string, len(row))
		for i, cell := range row {
			cells[i] = cellReplacer.Replace(cell)
		}
		if _, err := fmt.Fprintln(tw, strings.Join(cells, "\t")); err != nil {
			return err
		}
	}
	return tw.Flush()
}

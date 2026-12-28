package internal

import (
	"cmp"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"text/tabwriter"
	"time"
)

// ErrArtifactNotFound is returned when the tenant does not find an iFlow at the
// requested version.
var ErrArtifactNotFound = errors.New("not found on the tenant")

// IArtifactInspector is what `inco artifacts inspect` needs from the tenant.
type IArtifactInspector interface {
	RequestToken() error
	DesigntimeArtifact(id, version string) (DesigntimeInfo, bool, error)
	ListConfigurations(id, version string) ([]Configuration, error)
	ListResources(id, version string) ([]Resource, error)
}

var _ IArtifactInspector = (*BTPClient)(nil)

// Inspection is the designtime information of an iFlow. Resources is only
// meaningful when WithResources is true.
type Inspection struct {
	RequestedVersion string
	Info             DesigntimeInfo
	Parameters       []Configuration
	WithResources    bool
	Resources        []Resource
}

// ValidateArtifactID rejects an ID that is empty or contains '/', '\' or '..'.
func ValidateArtifactID(id string) error {
	if id == "" || strings.ContainsAny(id, `/\`) || strings.Contains(id, "..") {
		return fmt.Errorf("%w: id %q must not be empty nor contain '/', '\\' or '..'", ErrInvalidArtifact, id)
	}
	return nil
}

// ResolveInspectVersion returns version when set, otherwise the version of the
// single entry of artifacts with that id, otherwise active.
func ResolveInspectVersion(artifacts []Artifact, id, version string) (string, error) {
	if err := ValidateArtifactID(id); err != nil {
		return "", err
	}
	if version != "" {
		return version, nil
	}
	var entries []Artifact
	for _, artifact := range artifacts {
		if artifact.ID == id {
			entries = append(entries, artifact)
		}
	}
	if len(entries) == 1 && entries[0].Version != "" {
		return entries[0].Version, nil
	}
	return activeVersion, nil
}

// InspectArtifact authenticates, then reads the entity and the parameters of id
// at version, and its resources when withResources is set.
func InspectArtifact(client IArtifactInspector, id, version string, withResources bool) (Inspection, error) {
	if err := client.RequestToken(); err != nil {
		return Inspection{}, fmt.Errorf("RequestToken: %w", err)
	}
	info, found, err := client.DesigntimeArtifact(id, version)
	if err != nil {
		return Inspection{}, fmt.Errorf("reading %s (%s): %w", id, version, err)
	}
	if !found {
		return Inspection{}, fmt.Errorf("iFlow %s (%s): %w", id, version, ErrArtifactNotFound)
	}
	parameters, err := client.ListConfigurations(id, version)
	if err != nil {
		return Inspection{}, fmt.Errorf("reading parameters of %s (%s): %w", id, version, err)
	}
	slices.SortStableFunc(parameters, func(a, b Configuration) int { return cmp.Compare(a.Key, b.Key) })
	inspection := Inspection{RequestedVersion: version, Info: info, Parameters: parameters, WithResources: withResources}
	if withResources {
		resources, err := client.ListResources(id, version)
		if err != nil {
			return Inspection{}, fmt.Errorf("reading resources of %s (%s): %w", id, version, err)
		}
		slices.SortStableFunc(resources, func(a, b Resource) int {
			return cmp.Or(cmp.Compare(a.Type, b.Type), cmp.Compare(a.Name, b.Name))
		})
		inspection.Resources = resources
	}
	return inspection, nil
}

type inspectionJSON struct {
	ID               string          `json:"id"`
	Version          string          `json:"version"`
	RequestedVersion string          `json:"requestedVersion"`
	PackageID        string          `json:"packageId"`
	Name             string          `json:"name"`
	Description      string          `json:"description"`
	Sender           string          `json:"sender"`
	Receiver         string          `json:"receiver"`
	CreatedBy        string          `json:"createdBy"`
	Created          string          `json:"created"`
	ModifiedBy       string          `json:"modifiedBy"`
	Modified         string          `json:"modified"`
	Parameters       []parameterJSON `json:"parameters"`
	Resources        *[]resourceJSON `json:"resources,omitempty"`
}

type parameterJSON struct {
	Key      string `json:"key"`
	DataType string `json:"dataType"`
	Value    string `json:"value"`
}

type resourceJSON struct {
	Name           string `json:"name"`
	Type           string `json:"type"`
	ReferencedType string `json:"referencedType"`
	Size           string `json:"size"`
	SizeUnit       string `json:"sizeUnit"`
}

// RenderInspection writes the inspection as text, or as one JSON object.
func RenderInspection(inspection Inspection, w io.Writer, asJSON bool) error {
	if asJSON {
		return writeJSON(w, inspectionToJSON(inspection))
	}
	info := inspection.Info
	version := info.Version
	if inspection.RequestedVersion == activeVersion {
		version += " (" + activeVersion + ")"
	}
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	for _, line := range [][2]string{
		{"ID", info.ID},
		{"Version", version},
		{"Package", info.PackageID},
		{"Name", info.Name},
		{"Description", info.Description},
		{"Sender", info.Sender},
		{"Receiver", info.Receiver},
		{"Created", dateBy(info.CreatedAt, info.CreatedBy)},
		{"Modified", dateBy(info.ModifiedAt, info.ModifiedBy)},
	} {
		if _, err := fmt.Fprintf(tw, "%s\t%s\n", line[0], cellReplacer.Replace(line[1])); err != nil {
			return err
		}
	}
	if err := tw.Flush(); err != nil {
		return err
	}

	rows := make([][]string, 0, len(inspection.Parameters))
	for _, p := range inspection.Parameters {
		rows = append(rows, []string{p.Key, p.DataType, p.Value})
	}
	if _, err := fmt.Fprintln(w); err != nil {
		return err
	}
	if err := writeTable(w, []string{"PARAMETER", "TYPE", "VALUE"}, rows); err != nil {
		return err
	}
	if !inspection.WithResources {
		return nil
	}
	rows = make([][]string, 0, len(inspection.Resources))
	for _, r := range inspection.Resources {
		rows = append(rows, []string{r.Name, r.Type, r.ReferencedType, strings.TrimSpace(r.Size + " " + r.SizeUnit)})
	}
	if _, err := fmt.Fprintln(w); err != nil {
		return err
	}
	return writeTable(w, []string{"RESOURCE", "TYPE", "REFERENCED", "SIZE"}, rows)
}

func inspectionToJSON(inspection Inspection) inspectionJSON {
	info := inspection.Info
	out := inspectionJSON{
		ID: info.ID, Version: info.Version, RequestedVersion: inspection.RequestedVersion,
		PackageID: info.PackageID, Name: info.Name, Description: info.Description,
		Sender: info.Sender, Receiver: info.Receiver,
		CreatedBy: info.CreatedBy, Created: formatDate(info.CreatedAt),
		ModifiedBy: info.ModifiedBy, Modified: formatDate(info.ModifiedAt),
		Parameters: make([]parameterJSON, 0, len(inspection.Parameters)),
	}
	for _, p := range inspection.Parameters {
		out.Parameters = append(out.Parameters, parameterJSON{Key: p.Key, DataType: p.DataType, Value: p.Value})
	}
	if inspection.WithResources {
		resources := make([]resourceJSON, 0, len(inspection.Resources))
		for _, r := range inspection.Resources {
			resources = append(resources, resourceJSON{Name: r.Name, Type: r.Type, ReferencedType: r.ReferencedType, Size: r.Size, SizeUnit: r.SizeUnit})
		}
		out.Resources = &resources
	}
	return out
}

// formatDate returns t in RFC 3339 UTC, or an empty string for the zero time.
func formatDate(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}

// dateBy returns "<date> by <author>", leaving out what the tenant did not give.
func dateBy(t time.Time, author string) string {
	date := formatDate(t)
	switch {
	case date == "":
		return author
	case author == "":
		return date
	}
	return date + " by " + author
}

package internal

import (
	"fmt"
	"io"
	"strings"
	"text/tabwriter"
	"time"
)

// Runtime statuses and draft states shown by `inco artifacts runtime`.
const (
	RuntimeStatusNotDeployed     = "NOT_DEPLOYED"
	runtimeTypeIntegrationFlow   = "INTEGRATION_FLOW"
	DraftModified                = "modified"
	DraftUnchanged               = "unchanged"
	DraftNotFound                = "not-found"
	DraftUnknown                 = "unknown"
	runtimeDeployedOnLayout      = "2006-01-02T15:04:05.999999999"
	runtimeNotDeployedTextStatus = "NOT DEPLOYED"
)

// IRuntimeInspector is what `inco artifacts runtime` needs from the tenant.
type IRuntimeInspector interface {
	RequestToken() error
	RuntimeArtifact(id string) (RuntimeArtifact, bool, error)
	RuntimeErrorInformation(id string) (string, error)
	ServiceEndpoints(id string) ([]EntryPoint, error)
	DesigntimeArtifact(id, version string) (DesigntimeInfo, bool, error)
}

var _ IRuntimeInspector = (*BTPClient)(nil)

// DraftComparison tells whether the active draft of an iFlow was saved after
// its deployment.
type DraftComparison struct {
	State      string
	ModifiedAt time.Time
	ModifiedBy string
}

// RuntimeInspection is the runtime state of an artifact. When Deployed is
// false, only ID is set. Draft is nil for artifacts that are not iFlows.
type RuntimeInspection struct {
	ID          string
	Deployed    bool
	Runtime     RuntimeArtifact
	DeployedOn  time.Time
	Error       string
	EntryPoints []EntryPoint
	Draft       *DraftComparison
}

// InspectRuntime authenticates, then reads the runtime state of id, its error
// when it is in ERROR, its entry points and, for an iFlow, its active draft.
func InspectRuntime(client IRuntimeInspector, id string) (RuntimeInspection, error) {
	if err := client.RequestToken(); err != nil {
		return RuntimeInspection{}, fmt.Errorf("RequestToken: %w", err)
	}
	runtime, found, err := client.RuntimeArtifact(id)
	if err != nil {
		return RuntimeInspection{}, fmt.Errorf("reading runtime state of %s: %w", id, err)
	}
	if !found {
		return RuntimeInspection{ID: id}, nil
	}
	inspection := RuntimeInspection{ID: id, Deployed: true, Runtime: runtime}
	if deployedOn, err := time.ParseInLocation(runtimeDeployedOnLayout, runtime.DeployedOn, time.UTC); err == nil {
		inspection.DeployedOn = deployedOn
	}
	if runtime.Status == RuntimeStatusError {
		message, err := client.RuntimeErrorInformation(id)
		if err != nil {
			return RuntimeInspection{}, fmt.Errorf("reading error information of %s: %w", id, err)
		}
		inspection.Error = message
	}
	entryPoints, err := client.ServiceEndpoints(id)
	if err != nil {
		return RuntimeInspection{}, fmt.Errorf("reading entry points of %s: %w", id, err)
	}
	inspection.EntryPoints = entryPoints
	if runtime.Type == runtimeTypeIntegrationFlow {
		info, found, err := client.DesigntimeArtifact(id, activeVersion)
		if err != nil {
			return RuntimeInspection{}, fmt.Errorf("reading draft of %s: %w", id, err)
		}
		inspection.Draft = compareDraft(info, found, inspection.DeployedOn)
	}
	return inspection, nil
}

// compareDraft compares the modification of the draft with the deployment,
// to the millisecond.
func compareDraft(info DesigntimeInfo, found bool, deployedOn time.Time) *DraftComparison {
	if !found {
		return &DraftComparison{State: DraftNotFound}
	}
	draft := &DraftComparison{State: DraftUnknown, ModifiedAt: info.ModifiedAt, ModifiedBy: info.ModifiedBy}
	if info.ModifiedAt.IsZero() || deployedOn.IsZero() {
		return draft
	}
	if info.ModifiedAt.Truncate(time.Millisecond).After(deployedOn.Truncate(time.Millisecond)) {
		draft.State = DraftModified
	} else {
		draft.State = DraftUnchanged
	}
	return draft
}

type runtimeJSON struct {
	ID          string           `json:"id"`
	Name        string           `json:"name"`
	Type        string           `json:"type"`
	Status      string           `json:"status"`
	Version     string           `json:"version"`
	DeployedOn  string           `json:"deployedOn"`
	DeployedBy  string           `json:"deployedBy"`
	Error       *string          `json:"error,omitempty"`
	Draft       *draftJSON       `json:"draft,omitempty"`
	EntryPoints []entryPointJSON `json:"entryPoints"`
}

type draftJSON struct {
	State      string `json:"state"`
	Modified   string `json:"modified"`
	ModifiedBy string `json:"modifiedBy"`
}

type entryPointJSON struct {
	Protocol string `json:"protocol"`
	URL      string `json:"url"`
}

// RenderRuntime writes the runtime inspection as text, or as one JSON object.
func RenderRuntime(inspection RuntimeInspection, w io.Writer, asJSON bool) error {
	if asJSON {
		if !inspection.Deployed {
			return writeJSON(w, struct {
				ID     string `json:"id"`
				Status string `json:"status"`
			}{ID: inspection.ID, Status: RuntimeStatusNotDeployed})
		}
		return writeJSON(w, runtimeToJSON(inspection))
	}
	lines := [][2]string{{"ID", inspection.ID}}
	if !inspection.Deployed {
		lines = append(lines, [2]string{"Status", runtimeNotDeployedTextStatus})
		return writeKeyValues(w, lines)
	}
	runtime := inspection.Runtime
	lines = append(lines,
		[2]string{"Name", runtime.Name},
		[2]string{"Type", runtime.Type},
		[2]string{"Status", runtime.Status},
		[2]string{"Version", runtime.Version},
		[2]string{"Deployed", joinBy(deployedOnText(inspection), runtime.DeployedBy)},
	)
	if draft := inspection.Draft; draft != nil {
		lines = append(lines, [2]string{"Draft", draftText(*draft)})
	}
	if runtime.Status == RuntimeStatusError {
		lines = append(lines, [2]string{"Error", inspection.Error})
	}
	if err := writeKeyValues(w, lines); err != nil {
		return err
	}
	rows := make([][]string, 0, len(inspection.EntryPoints))
	for _, e := range inspection.EntryPoints {
		rows = append(rows, []string{e.Protocol, e.URL})
	}
	if _, err := fmt.Fprintln(w); err != nil {
		return err
	}
	return writeTable(w, []string{"PROTOCOL", "URL"}, rows)
}

func runtimeToJSON(inspection RuntimeInspection) runtimeJSON {
	runtime := inspection.Runtime
	out := runtimeJSON{
		ID: inspection.ID, Name: runtime.Name, Type: runtime.Type, Status: runtime.Status,
		Version: runtime.Version, DeployedOn: deployedOnText(inspection), DeployedBy: runtime.DeployedBy,
		EntryPoints: make([]entryPointJSON, 0, len(inspection.EntryPoints)),
	}
	if runtime.Status == RuntimeStatusError {
		message := inspection.Error
		out.Error = &message
	}
	if draft := inspection.Draft; draft != nil {
		out.Draft = &draftJSON{State: draft.State, Modified: formatDate(draft.ModifiedAt), ModifiedBy: draft.ModifiedBy}
	}
	for _, e := range inspection.EntryPoints {
		out.EntryPoints = append(out.EntryPoints, entryPointJSON{Protocol: e.Protocol, URL: e.URL})
	}
	return out
}

// deployedOnText is the deployment date in RFC 3339 UTC, or as the tenant
// gives it when it cannot be read.
func deployedOnText(inspection RuntimeInspection) string {
	if inspection.DeployedOn.IsZero() {
		return inspection.Runtime.DeployedOn
	}
	return formatDate(inspection.DeployedOn)
}

func draftText(draft DraftComparison) string {
	switch draft.State {
	case DraftModified:
		return "modified since deployment, " + joinBy(formatDate(draft.ModifiedAt), draft.ModifiedBy)
	case DraftUnchanged:
		return "unchanged since deployment"
	case DraftNotFound:
		return "not found on the tenant"
	}
	return "unknown, the dates cannot be compared"
}

// joinBy returns "<date> by <author>", leaving out what is empty.
func joinBy(date, author string) string {
	switch {
	case date == "":
		return author
	case author == "":
		return date
	}
	return date + " by " + author
}

// writeKeyValues writes aligned "key  value" lines.
func writeKeyValues(w io.Writer, lines [][2]string) error {
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	for _, line := range lines {
		if _, err := fmt.Fprintf(tw, "%s\t%s\n", line[0], cellReplacer.Replace(strings.TrimSpace(line[1]))); err != nil {
			return err
		}
	}
	return tw.Flush()
}

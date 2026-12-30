package internal

import (
	"cmp"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/goccy/go-yaml"
	"github.com/goccy/go-yaml/ast"
	"github.com/goccy/go-yaml/parser"
)

// Finding is a problem of the manifest, at a line of the file. Path locates it
// in the document, such as artifacts[2].e2e[1]; it is empty at the root.
type Finding struct {
	Line    int
	Path    string
	Message string
	Warning bool
	// File, when set, is the file of a finding outside the manifest; it has no line.
	File string
}

// Validation is the result of ValidateManifest. Artifacts is the number of
// entries of the artifacts list.
type Validation struct {
	Findings  []Finding
	Artifacts int
}

// Errors returns the number of findings that are not warnings.
func (v Validation) Errors() int {
	n := 0
	for _, f := range v.Findings {
		if !f.Warning {
			n++
		}
	}
	return n
}

var versionPattern = regexp.MustCompile(`^(active|[0-9]+\.[0-9]+\.[0-9]+)$`)

// keyKind is the kind of value a key of the manifest accepts.
type keyKind int

const (
	kindScalar keyKind = iota
	kindBool
	kindArtifacts
	kindE2E
	kindParameters
	kindObsolete
)

// The keys that inco reads, by mapping. They follow the yaml tags of Config,
// Artifact and E2ECopy.
var (
	rootKeys = map[string]keyKind{"tokenURL": kindScalar, "url": kindScalar, "artifacts": kindArtifacts,
		"testPaths": kindObsolete, "uploadScripts": kindObsolete}
	entryKeys = map[string]keyKind{"id": kindScalar, "package": kindScalar, "version": kindScalar,
		"purpose": kindScalar, "e2e_live": kindBool, "e2e": kindE2E}
	copyKeys = map[string]keyKind{"id": kindScalar, "package": kindScalar, "suite": kindScalar, "parameters": kindParameters}
)

// validator walks the syntax tree of the manifest and collects findings.
type validator struct {
	findings   []Finding
	typeErrors bool
	// entryLines and copyLines hold the line of each entry, and of each copy
	// of each entry, in the order of the file.
	entryLines []int
	copyLines  [][]int
	artifacts  int
}

func (v *validator) add(line int, path, format string, args ...any) {
	v.findings = append(v.findings, Finding{Line: line, Path: path, Message: fmt.Sprintf(format, args...)})
}

func (v *validator) typeError(node ast.Node, path, format string, args ...any) {
	v.typeErrors = true
	v.add(lineOf(node), path, format, args...)
}

// ValidateManifest checks the manifest without contacting the tenant: YAML
// syntax, unknown keys, value types, the rules of Validate and ValidateE2E on
// every entry, version format, and IDs declared more than once. The findings
// are sorted by line.
func ValidateManifest(data []byte) Validation {
	file, err := parser.ParseBytes(data, 0)
	if err != nil {
		return Validation{Findings: []Finding{{Line: errorLine(err), Message: "invalid YAML: " + syntaxMessage(err)}}}
	}
	v := &validator{}
	var body ast.Node
	if len(file.Docs) > 0 {
		body = unwrap(file.Docs[0].Body)
	}
	if len(file.Docs) > 1 {
		v.add(lineOf(file.Docs[1]), "", "the file must hold a single YAML document")
	}
	if body != nil {
		if mapping, ok := body.(*ast.MappingNode); ok {
			v.walkRoot(mapping)
		} else if body.Type() != ast.NullType {
			v.typeError(body, "", "the root must be a mapping of keys")
		}
	}
	if !v.typeErrors {
		v.checkRules(data)
	}
	slices.SortStableFunc(v.findings, func(a, b Finding) int {
		return cmp.Or(cmp.Compare(a.Line, b.Line), cmp.Compare(a.Path, b.Path))
	})
	return Validation{Findings: v.findings, Artifacts: v.artifacts}
}

func (v *validator) walkRoot(root *ast.MappingNode) {
	for _, kv := range root.Values {
		key := keyName(kv)
		kind, known := rootKeys[key]
		switch {
		case !known:
			v.add(lineOf(kv), "", "unknown key %q", key)
		case kind == kindObsolete:
			v.findings = append(v.findings, Finding{Line: lineOf(kv), Message: fmt.Sprintf("%s is no longer used by inco: remove it", key), Warning: true})
		case kind == kindArtifacts:
			v.walkArtifacts(kv.Value)
		default:
			v.checkKind(kind, kv.Value, key)
		}
	}
}

func (v *validator) walkArtifacts(node ast.Node) {
	node = unwrap(node)
	if node == nil || node.Type() == ast.NullType {
		return
	}
	sequence, ok := node.(*ast.SequenceNode)
	if !ok {
		v.typeError(node, "artifacts", "must be a list of entries")
		return
	}
	v.artifacts = len(sequence.Values)
	for i, item := range sequence.Values {
		path := fmt.Sprintf("artifacts[%d]", i)
		item = unwrap(item)
		v.entryLines = append(v.entryLines, lineOf(item))
		v.copyLines = append(v.copyLines, nil)
		mapping, ok := item.(*ast.MappingNode)
		if !ok {
			v.typeError(item, path, "must be a mapping with id, package and version")
			continue
		}
		for _, kv := range mapping.Values {
			key := keyName(kv)
			kind, known := entryKeys[key]
			switch {
			case !known:
				v.add(lineOf(kv), path, "unknown key %q", key)
			case kind == kindE2E:
				v.walkE2E(i, kv.Value, path+".e2e")
			default:
				v.checkKind(kind, kv.Value, path+"."+key)
				if key == "version" {
					v.checkVersion(kv.Value, path)
				}
			}
		}
	}
}

func (v *validator) walkE2E(entry int, node ast.Node, path string) {
	node = unwrap(node)
	switch n := node.(type) {
	case *ast.MappingNode:
		v.walkCopy(entry, n, path)
	case *ast.SequenceNode:
		for j, item := range n.Values {
			itemPath := fmt.Sprintf("%s[%d]", path, j)
			if mapping, ok := unwrap(item).(*ast.MappingNode); ok {
				v.walkCopy(entry, mapping, itemPath)
			} else {
				v.typeError(item, itemPath, "must be a mapping with id and package")
			}
		}
	default:
		if node != nil && node.Type() != ast.NullType {
			v.typeError(node, path, "must be a mapping or a list of mappings")
		}
	}
}

func (v *validator) walkCopy(entry int, copy *ast.MappingNode, path string) {
	v.copyLines[entry] = append(v.copyLines[entry], lineOf(copy))
	for _, kv := range copy.Values {
		key := keyName(kv)
		kind, known := copyKeys[key]
		if !known {
			v.add(lineOf(kv), path, "unknown key %q", key)
			continue
		}
		v.checkKind(kind, kv.Value, path+"."+key)
	}
}

// checkVersion reports a version that is neither active nor x.y.z, as written
// in the file: YAML reads 1.0 as a number, which inco would receive as "1".
func (v *validator) checkVersion(node ast.Node, path string) {
	node = unwrap(node)
	if node == nil || !isScalar(node) || node.GetToken() == nil {
		return
	}
	if text := node.GetToken().Value; text != "" && !versionPattern.MatchString(text) {
		v.add(lineOf(node), path, "version %q must be %q or x.y.z, such as 1.0.7", text, activeVersion)
	}
}

// checkKind reports a value whose node type does not fit kind.
func (v *validator) checkKind(kind keyKind, node ast.Node, path string) {
	node = unwrap(node)
	if node == nil || node.Type() == ast.NullType || node.Type() == ast.AliasType {
		return
	}
	switch kind {
	case kindScalar:
		if !isScalar(node) {
			v.typeError(node, path, "must be a single value, not a list or a mapping")
		}
	case kindBool:
		if node.Type() != ast.BoolType {
			v.typeError(node, path, "must be true or false")
		}
	case kindParameters:
		mapping, ok := node.(*ast.MappingNode)
		if !ok {
			v.typeError(node, path, "must be a mapping of parameter names to values")
			return
		}
		for _, kv := range mapping.Values {
			if value := unwrap(kv.Value); value != nil && !isScalar(value) && value.Type() != ast.NullType {
				v.typeError(value, path+"."+keyName(kv), "must be a single value, not a list or a mapping")
			}
		}
	}
}

// checkRules decodes the manifest and applies the rules of inco on entries.
func (v *validator) checkRules(data []byte) {
	cfg, err := LoadConfig(data)
	if err != nil {
		cause := errors.New(strings.TrimPrefix(err.Error(), ErrUnreadableManifest.Error()+": "))
		v.add(errorLine(cause), "", "%s", syntaxMessage(cause))
		return
	}
	if len(cfg.Artifacts) != len(v.entryLines) {
		return
	}
	idLines := map[string]int{}
	copyOwners := map[string]struct{ entry, line int }{}
	for i, artifact := range cfg.Artifacts {
		path, line := fmt.Sprintf("artifacts[%d]", i), v.entryLines[i]
		if err := artifact.ValidateE2E(); err != nil {
			v.add(line, path, "%s", strings.TrimPrefix(err.Error(), ErrInvalidArtifact.Error()+": "))
		}
		if artifact.ID == "" {
			continue
		}
		if first, ok := idLines[artifact.ID]; ok {
			v.add(line, path, "id %q is already declared at line %d", artifact.ID, first)
		} else {
			idLines[artifact.ID] = line
		}
	}
	for i, artifact := range cfg.Artifacts {
		for j, copy := range artifact.E2E {
			if copy.ID == "" || j >= len(v.copyLines[i]) {
				continue
			}
			path, line := copyPath(artifact, i, j), v.copyLines[i][j]
			if entryLine, ok := idLines[copy.ID]; ok && copy.ID != artifact.ID {
				v.add(line, path, "e2e copy id %q is already the id of the entry at line %d", copy.ID, entryLine)
			}
			if owner, ok := copyOwners[copy.ID]; ok && owner.entry != i {
				v.add(line, path, "e2e copy id %q is already used by the copy at line %d", copy.ID, owner.line)
			} else if !ok {
				copyOwners[copy.ID] = struct{ entry, line int }{i, line}
			}
		}
	}
}

// copyPath is the path of copy j of entry i, without index for a single copy
// written as a mapping.
func copyPath(artifact Artifact, i, j int) string {
	if len(artifact.E2E) == 1 {
		return fmt.Sprintf("artifacts[%d].e2e", i)
	}
	return fmt.Sprintf("artifacts[%d].e2e[%d]", i, j)
}

// RenderValidation writes the findings, one per line, then a summary.
func RenderValidation(validation Validation, path string, w io.Writer) error {
	warnings := 0
	for _, f := range validation.Findings {
		location := fmt.Sprintf("%s:%d", path, f.Line)
		if f.File != "" {
			location = f.File
		}
		if f.Path != "" {
			location += ": " + f.Path
		}
		prefix := ""
		if f.Warning {
			prefix, warnings = "warning: ", warnings+1
		}
		if _, err := fmt.Fprintf(w, "%s%s: %s\n", prefix, location, f.Message); err != nil {
			return err
		}
	}
	warningText := ""
	if warnings > 0 {
		warningText = fmt.Sprintf(", %d %s", warnings, pluralWord(warnings, "warning"))
	}
	if errs := validation.Errors(); errs > 0 {
		_, err := fmt.Fprintf(w, "%s: %d %s%s\n", path, errs, pluralWord(errs, "error"), warningText)
		return err
	}
	_, err := fmt.Fprintf(w, "%s is valid: %d %s%s\n", path, validation.Artifacts, pluralWord(validation.Artifacts, "artifact"), warningText)
	return err
}

// CheckLineEndingRule returns a warning when dir is in a git repository and
// its .gitattributes does not turn off line-ending conversion for packages/.
func CheckLineEndingRule(dir string) (Finding, bool) {
	if !InGitRepository(dir) {
		return Finding{}, false
	}
	content, err := os.ReadFile(filepath.Join(dir, GitAttributesFile))
	if err == nil && HasLineEndingRule(content) {
		return Finding{}, false
	}
	return Finding{File: GitAttributesFile, Warning: true, Message: fmt.Sprintf(
		"git may convert the line endings of the artifacts under packages/; to keep them as on the tenant: "+
			"1. add the line %q to %s, 2. run inco pull again to restore the files, 3. commit both (see %s)",
		LineEndingRule, GitAttributesFile, LineEndingsGuide)}, true
}

func pluralForm(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

func pluralWord(n int, word string) string {
	if n == 1 {
		return word
	}
	return word + "s"
}

// unwrap returns the value under anchors and tags.
func unwrap(node ast.Node) ast.Node {
	for {
		switch n := node.(type) {
		case *ast.AnchorNode:
			node = n.Value
		case *ast.TagNode:
			node = n.Value
		default:
			return node
		}
	}
}

func isScalar(node ast.Node) bool {
	switch node.Type() {
	case ast.StringType, ast.IntegerType, ast.FloatType, ast.BoolType, ast.LiteralType, ast.InfinityType, ast.NanType:
		return true
	}
	return false
}

func keyName(kv *ast.MappingValueNode) string {
	if s, ok := kv.Key.(*ast.StringNode); ok {
		return s.Value
	}
	return kv.Key.String()
}

func lineOf(node ast.Node) int {
	if node == nil || node.GetToken() == nil {
		return 0
	}
	return node.GetToken().Position.Line
}

// errorLine returns the line of a goccy error, from its token when it has
// one, otherwise from its "[line:column]" prefix.
func errorLine(err error) int {
	var syntax *yaml.SyntaxError
	if errors.As(err, &syntax) && syntax.Token != nil {
		return syntax.Token.Position.Line
	}
	var line int
	text := err.Error()
	if i := strings.Index(text, "["); i >= 0 {
		fmt.Sscanf(text[i:], "[%d:", &line)
	}
	return line
}

// syntaxMessage is the first line of a goccy error, without its position.
func syntaxMessage(err error) string {
	var syntax *yaml.SyntaxError
	if errors.As(err, &syntax) {
		return syntax.Message
	}
	text, _, _ := strings.Cut(err.Error(), "\n")
	if i := strings.Index(text, "] "); strings.HasPrefix(text, "[") && i >= 0 {
		text = text[i+2:]
	}
	return text
}

package internal

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestParseSelectionValues(t *testing.T) {
	require.Equal(t, []string{"a", "b", "c"}, ParseSelectionValues([]string{" a,b ", "a", ",c,"}))
	require.Empty(t, ParseSelectionValues([]string{"", " , "}))
}

func TestSelectArtifacts(t *testing.T) {
	artifacts := []Artifact{
		{ID: "A", Package: "P", Version: "active"},
		{ID: "B", Package: "P", Version: "active"},
		{ID: "C", Package: "Q", Version: "1.0.3"},
		{ID: "A", Package: "R", Version: "active"},
		{ID: "Q", Package: "S", Version: "active"},
	}
	ids := func(selected []Artifact) []string {
		out := []string{}
		for _, a := range selected {
			out = append(out, a.ID+"@"+a.Package)
		}
		return out
	}

	tests := []struct {
		name     string
		ids      []string
		packages []string
		want     []string
		errParts []string
	}{
		{name: "ByID", ids: []string{"B"}, want: []string{"B@P"}},
		{name: "IDDeclaredTwice", ids: []string{"A"}, want: []string{"A@P", "A@R"}},
		{name: "ByPackage", packages: []string{"P"}, want: []string{"A@P", "B@P"}},
		{name: "UnionInManifestOrder", ids: []string{"C"}, packages: []string{"P"}, want: []string{"A@P", "B@P", "C@Q"}},
		{name: "Duplicates", ids: []string{"B", "B"}, packages: []string{"P", "P"}, want: []string{"A@P", "B@P"}},
		{name: "IDAndPackageShareAName", ids: []string{"Q"}, want: []string{"Q@S"}},
		{name: "PackageAndIDShareAName", packages: []string{"Q"}, want: []string{"C@Q"}},
		{name: "OneUnknown", ids: []string{"A", "X"}, errParts: []string{`artifact "X"`}},
		{name: "SeveralUnknown", ids: []string{"X"}, packages: []string{"P", "Y"}, errParts: []string{`artifact "X"`, `package "Y"`}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			selected, err := SelectArtifacts(artifacts, tt.ids, tt.packages)
			if tt.errParts != nil {
				require.ErrorIs(t, err, ErrSelection)
				for _, part := range tt.errParts {
					require.ErrorContains(t, err, part)
				}
				require.Nil(t, selected)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tt.want, ids(selected))
		})
	}
}

package runner

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"axk.sh/sherry/internal/capture"
	"axk.sh/sherry/internal/words"
)

// Replacements of the ref text in __sherry_p by the value in __sherry_r, for
// variable %[1]s. The quoted pattern and replacement match and insert literally.
const (
	refScalarScript = `%[1]s=${%[1]s//"$__sherry_p"/"$__sherry_r"}` + "\n"
	refArrayScript  = `for __sherry_k in "${!%[1]s[@]}"; do ` +
		`%[1]s[$__sherry_k]=${%[1]s[$__sherry_k]//"$__sherry_p"/"$__sherry_r"}; done` + "\n"
)

// RefScript returns bash source that replaces every ref text in the
// restored variables with its value. It runs right after the restore. The
// quoted pattern and replacement keep the value literal.
func RefScript(restore capture.Delta, refs map[string]string) (string, error) {
	var b strings.Builder

	byName := func(a, b capture.Key) int { return strings.Compare(a.Name, b.Name) }
	names := slices.SortedFunc(maps.Keys(restore.Set), byName)

	for _, key := range names {
		decl := restore.Set[key]
		if key.Kind != capture.Var || capture.ReadOnly(decl) || !words.IsIdent(key.Name) {
			continue
		}

		for _, ref := range slices.Sorted(maps.Keys(refs)) {
			if !strings.Contains(decl, ref) {
				continue
			}

			pattern, err := words.Quote(ref)
			if err != nil {
				return "", fmt.Errorf("ref %s: %w", ref, err)
			}

			value, err := words.Quote(refs[ref])
			if err != nil {
				return "", fmt.Errorf("ref %s value: %w", ref, err)
			}

			fmt.Fprintf(&b, "__sherry_p=%s __sherry_r=%s\n", pattern, value)

			if capture.Array(decl) {
				fmt.Fprintf(&b, refArrayScript, key.Name)
			} else {
				fmt.Fprintf(&b, refScalarScript, key.Name)
			}
		}
	}

	if b.Len() > 0 {
		b.WriteString("unset __sherry_p __sherry_r __sherry_k\n")
	}

	return b.String(), nil
}

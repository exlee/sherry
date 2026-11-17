// Package capture turns bash state snapshots into deltas that carry the
// outputs of one cell into the cells after it.
//
// A snapshot is written by the bash snippet in SnapshotFunc. It holds one
// record per variable and per function: kind NUL name NUL declaration NUL.
// The declaration is the output of `declare -p` or `declare -f`, which bash
// can evaluate again to restore the value.
package capture

import (
	"bytes"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"axk.sh/sherry/internal/words"
)

// Kind tells variables and functions apart.
type Kind byte

// Record kinds.
const (
	Var  Kind = 'v'
	Func Kind = 'f'
)

// Key names one variable or function.
type Key struct {
	Kind Kind
	Name string
}

func (k Key) String() string { return string(k.Kind) + ":" + k.Name }

// Snapshot maps every key to its declaration.
type Snapshot map[Key]string

// ErrMalformed is returned for a snapshot that is not a list of records.
var ErrMalformed = errors.New("malformed snapshot")

const fieldsPerRecord = 3

// ParseSnapshot decodes the records written by SnapshotFunc.
func ParseSnapshot(data []byte) (Snapshot, error) {
	snap := Snapshot{}
	if len(data) == 0 {
		return snap, nil
	}

	if data[len(data)-1] != 0 {
		return nil, fmt.Errorf("%w: missing final NUL", ErrMalformed)
	}

	fields := bytes.Split(data[:len(data)-1], []byte{0})
	if len(fields)%fieldsPerRecord != 0 {
		return nil, fmt.Errorf("%w: %d fields", ErrMalformed, len(fields))
	}

	for i := 0; i < len(fields); i += fieldsPerRecord {
		kind, name := fields[i], string(fields[i+1])
		if len(kind) != 1 || (Kind(kind[0]) != Var && Kind(kind[0]) != Func) || !words.IsIdent(name) {
			return nil, fmt.Errorf("%w: record %q %q", ErrMalformed, kind, name)
		}

		snap[Key{Kind: Kind(kind[0]), Name: name}] = string(fields[i+2])
	}

	return snap, nil
}

// Encode writes the snapshot in the format that ParseSnapshot reads.
func (s Snapshot) Encode() []byte {
	var buf bytes.Buffer

	for _, key := range sortedKeys(s) {
		buf.WriteByte(byte(key.Kind))
		buf.WriteByte(0)
		buf.WriteString(key.Name)
		buf.WriteByte(0)
		buf.WriteString(s[key])
		buf.WriteByte(0)
	}

	return buf.Bytes()
}

// Delta is the change that one cell made to the shell state.
type Delta struct {
	Set   map[Key]string `json:"-"`
	Unset []Key          `json:"-"`
}

// Diff returns the change from before to after. Read-only variables are
// skipped, because bash refuses to declare them again.
func Diff(before, after Snapshot) Delta {
	delta := Delta{Set: map[Key]string{}}

	for key, decl := range after {
		if old, ok := before[key]; (!ok || old != decl) && !ReadOnly(decl) {
			delta.Set[key] = decl
		}
	}

	for key, decl := range before {
		if _, ok := after[key]; !ok && !ReadOnly(decl) {
			delta.Unset = append(delta.Unset, key)
		}
	}

	slices.SortFunc(delta.Unset, compareKeys)

	return delta
}

// Apply returns s with the delta applied. s is not changed.
func (d Delta) Apply(s Snapshot) Snapshot {
	out := maps.Clone(s)
	if out == nil {
		out = Snapshot{}
	}

	for _, key := range d.Unset {
		delete(out, key)
	}

	maps.Copy(out, d.Set)

	return out
}

// Then returns the delta that applies d and then next.
func (d Delta) Then(next Delta) Delta {
	out := Delta{Set: maps.Clone(d.Set)}
	if out.Set == nil {
		out.Set = map[Key]string{}
	}

	unset := map[Key]bool{}
	for _, key := range d.Unset {
		unset[key] = true
	}

	for _, key := range next.Unset {
		delete(out.Set, key)

		unset[key] = true
	}

	for key, decl := range next.Set {
		out.Set[key] = decl

		delete(unset, key)
	}

	out.Unset = slices.SortedFunc(maps.Keys(unset), compareKeys)

	return out
}

// Keys returns every key that the delta sets or unsets, sorted.
func (d Delta) Keys() []Key {
	keys := slices.Collect(maps.Keys(d.Set))
	keys = append(keys, d.Unset...)
	slices.SortFunc(keys, compareKeys)

	return slices.Compact(keys)
}

// Changed returns the keys whose state differs between d and other.
func (d Delta) Changed(other Delta) []Key {
	var changed []Key

	for _, key := range append(d.Keys(), other.Keys()...) {
		if d.state(key) != other.state(key) {
			changed = append(changed, key)
		}
	}

	slices.SortFunc(changed, compareKeys)

	return slices.Compact(changed)
}

// Script returns bash source that applies the delta when it is sourced at
// the top level of a script.
func (d Delta) Script() string {
	var b strings.Builder

	for _, key := range d.Unset {
		flag := "-v"
		if key.Kind == Func {
			flag = "-f"
		}

		fmt.Fprintf(&b, "unset %s %s\n", flag, key.Name)
	}

	for _, key := range sortedKeys(d.Set) {
		b.WriteString(d.Set[key])
		b.WriteString("\n")
	}

	return b.String()
}

func (d Delta) state(key Key) string {
	if decl, ok := d.Set[key]; ok {
		return decl
	}

	if slices.Contains(d.Unset, key) {
		return unsetState
	}

	return ""
}

const unsetState = "\x00unset"

// ReadOnly reports whether a `declare -p` line declares a read-only variable.
func ReadOnly(decl string) bool {
	flags, ok := declFlags(decl)

	return ok && strings.ContainsRune(flags, 'r')
}

// Array reports whether a `declare -p` line declares an indexed or
// associative array.
func Array(decl string) bool {
	flags, ok := declFlags(decl)

	return ok && strings.ContainsAny(flags, "aA")
}

// Exported reports whether a `declare -p` line declares an exported variable.
func Exported(decl string) bool {
	flags, ok := declFlags(decl)

	return ok && strings.ContainsRune(flags, 'x')
}

func declFlags(decl string) (string, bool) {
	rest, ok := strings.CutPrefix(decl, "declare -")
	if !ok {
		return "", false
	}

	flags, _, _ := strings.Cut(rest, " ")

	return flags, true
}

func compareKeys(a, b Key) int {
	if a.Kind != b.Kind {
		return int(a.Kind) - int(b.Kind)
	}

	return strings.Compare(a.Name, b.Name)
}

func sortedKeys(m map[Key]string) []Key {
	return slices.SortedFunc(maps.Keys(m), compareKeys)
}

// Skipped lists the bash variables that never count as cell outputs: shell
// internals and values that change on every run.
func Skipped() []string {
	return []string{
		"BASH*", "_", "PIPESTATUS", "FUNCNAME", "LINENO", "RANDOM", "SRANDOM", "SECONDS",
		"EPOCHSECONDS", "EPOCHREALTIME", "HISTCMD", "SHLVL", "PWD", "OLDPWD", "COLUMNS", "LINES",
		"OPTIND", "OPTARG", "OPTERR", "PPID", "UID", "EUID", "GROUPS", "HOSTNAME", "HOSTTYPE",
		"MACHTYPE", "OSTYPE", "IFS", "PS1", "PS2", "PS4", "SHELLOPTS", "DIRSTACK", "COMP_WORDBREAKS",
		"__sherry*",
	}
}

// SkippedFuncs lists functions that sherry defines itself.
func SkippedFuncs() []string {
	return []string{"__sherry*", "sherry"}
}

// SnapshotFunc is bash source for __sherry_snap FILE, which writes the
// snapshot of all variables and functions to FILE. It runs on bash 3.2.
func SnapshotFunc() string {
	return `__sherry_snap() {
  local IFS=$' \t\n' __sherry_n
  {
    for __sherry_n in $(compgen -v); do
      case $__sherry_n in ` + strings.Join(Skipped(), "|") + `) continue ;; esac
      printf 'v\0%s\0%s\0' "$__sherry_n" "$(declare -p "$__sherry_n" 2>/dev/null)"
    done
    for __sherry_n in $(compgen -A function); do
      case $__sherry_n in ` + strings.Join(SkippedFuncs(), "|") + `) continue ;; esac
      printf 'f\0%s\0%s\0' "$__sherry_n" "$(declare -f "$__sherry_n")"
    done
  } > "$1"
}
`
}

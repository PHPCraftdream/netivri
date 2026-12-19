package config

import (
	"errors"
	"maps"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"github.com/ktav-lang/golang/pure"

	"github.com/PHPCraftdream/netivri/internal/cli"
)

// The edited source no longer has the shape the edit was planned for.
var errEditShape = errors.New("edited source changed shape")

// Compare typed renders, not the sparse source: omitted defaults, unknown
// keys and noncanonical spellings are not changes.
func editConfig(src, target string, cfg *Config) (string, error) {
	raw, err := pure.LoadsStrict(src)
	if err != nil {
		return "", configFromBindingError(err)
	}
	original, err := ktavLoadsIntoConfig(src)
	if err != nil {
		return "", err
	}
	original.normalizeAccountLists()
	before, err := Marshal(original)
	if err != nil {
		return "", err
	}
	old, err := pure.Loads(before)
	if err != nil {
		return "", configFromBindingError(err)
	}
	next, err := pure.Loads(target)
	if err != nil {
		return "", configFromBindingError(err)
	}
	out, err := editValue(src, nil, raw, old, next)
	if err != nil {
		return "", editRefused(err)
	}
	if out != src {
		out = refreshHeader(out)
	}
	if err := ktavLoadsStrict(out); err != nil {
		return "", configFromBindingError(err)
	}
	check, err := ktavLoadsIntoConfig(out)
	if err != nil {
		return "", err
	}
	check.normalizeAccountLists()
	if !configEqual(check, cfg) {
		return "", invalid("the edited configuration does not round-trip")
	}
	return out, nil
}

// The messages carry no source text: it may hold logins and passwords.
func editRefused(err error) *cli.Error {
	var kerr *pure.Error
	if errors.As(err, &kerr) && kerr.Class == "EditUnsupported" {
		e := invalid("the configuration file was not changed: saving would lose its comments or layout (Ktav %s)", kerr.Class)
		e.Hint = "move comments out of the list or section being changed, or edit config.ktav by hand; see netivri help config"
		return e
	}
	class := "edit failed"
	if kerr != nil && kerr.Class != "" {
		class = kerr.Class
	}
	return invalid("the configuration file was not changed: Ktav could not edit it (%s)", class)
}

// Files written before targeted edits start with a header that no longer
// holds. Only that exact text is replaced, and only when an edit happens.
const (
	legacyHeaderLead = "## Managed by netivri: this file is rewritten on change and comments are not preserved."
	legacyHeaderTail = "## Keep personal notes in a separate file."
)

func refreshHeader(src string) string {
	body := strings.TrimPrefix(src, string(rune(0xFEFF)))
	bom := src[:len(src)-len(body)]
	for _, eol := range []string{"\r\n", "\n"} {
		if rest, ok := strings.CutPrefix(body, legacyHeaderLead+eol+legacyHeaderTail+eol); ok {
			return bom + strings.TrimSuffix(managedHeader, "\n") + eol + rest
		}
	}
	return src
}

func editValue(src string, path []string, raw, old, next any) (string, error) {
	if reflect.DeepEqual(old, next) {
		return src, nil
	}
	if obj, ok := raw.(map[string]any); ok {
		from, _ := old.(map[string]any)
		to, object := next.(map[string]any)
		if object || next == nil {
			return editObject(src, path, obj, from, to)
		}
	}
	if items, ok := raw.([]any); ok {
		from, _ := old.([]any)
		to, array := next.([]any)
		if array && len(items) == len(from) {
			return editArray(src, path, items, from, to)
		}
	}
	if next == nil {
		return pure.RemoveValueSegments(src, path)
	}
	return pure.EditValueSegments(src, path, next)
}

func editObject(src string, path []string, raw, old, next map[string]any) (string, error) {
	keys := maps.Clone(next)
	if keys == nil {
		keys = make(map[string]any)
	}
	maps.Copy(keys, old)
	for _, key := range slices.Sorted(maps.Keys(keys)) {
		if reflect.DeepEqual(old[key], next[key]) {
			continue
		}
		child := append(slices.Clone(path), key)
		var err error
		if value, exists := raw[key]; exists {
			src, err = editValue(src, child, value, old[key], next[key])
		} else if value, adding := next[key]; adding {
			// A missing section can still have defaults in the typed render.
			if fields, ok := value.(map[string]any); ok {
				defaults, _ := old[key].(map[string]any)
				fields = maps.Clone(fields)
				maps.DeleteFunc(fields, func(k string, v any) bool { return reflect.DeepEqual(defaults[k], v) })
				value = fields
			}
			src, err = insertSetting(src, child, value)
		}
		if err != nil {
			return "", err
		}
	}
	return src, nil
}

// A section defined by dotted keys has no container to insert into.
// Append a sibling and verify the entire tree, including unknown keys.
func insertSetting(src string, path []string, value any) (string, error) {
	out, err := pure.InsertValueSegments(src, path, value)
	var editErr *pure.Error
	if len(path) != 2 || !errors.As(err, &editErr) || editErr.Class != "EditUnsupported" {
		return out, err
	}
	before, parseErr := pure.LoadsStrict(src)
	root, ok := before.(map[string]any)
	section, found := root[path[0]].(map[string]any)
	if parseErr != nil || !ok || !found {
		return "", err
	}
	if _, exists := section[path[1]]; exists {
		return "", err
	}
	pair, renderErr := pure.Dumps(map[string]any{path[1]: value})
	if renderErr != nil {
		return "", renderErr
	}
	eol := "\n"
	if strings.Contains(src, "\r\n") {
		eol = "\r\n"
	} else if strings.Contains(src, "\r") && !strings.Contains(src, "\n") {
		eol = "\r"
	}
	pair = path[0] + "." + strings.ReplaceAll(strings.TrimSuffix(pair, "\n"), "\n", eol)
	if strings.HasSuffix(src, eol) {
		out = src + pair + eol
	} else {
		out = src + eol + pair
	}
	section[path[1]] = value
	after, parseErr := pure.LoadsStrict(out)
	if parseErr != nil || !reflect.DeepEqual(before, after) {
		return "", err
	}
	return out, nil
}

func editArray(src string, path []string, raw, old, next []any) (string, error) {
	if len(next) > len(old) {
		// Ktav cannot insert an array element. Edit the shared items in place,
		// then replace the array with its current items (unrecognised fields
		// included) followed by the new ones.
		var err error
		if src, err = editArray(src, path, raw, old, next[:len(old)]); err != nil {
			return "", err
		}
		current, err := valueAt(src, path)
		items, ok := current.([]any)
		if err != nil || !ok || len(items) != len(old) {
			return "", errEditShape
		}
		return pure.EditValueSegments(src, path, slices.Concat(items, next[len(old):]))
	}
	for i := 0; i < len(old); i++ {
		var err error
		child := append(slices.Clone(path), strconv.Itoa(i))
		if len(old) > len(next) && (i == len(next) || !reflect.DeepEqual(old[i], next[i])) {
			src, err = pure.RemoveValueSegments(src, child)
			old = slices.Delete(old, i, i+1)
			raw = slices.Delete(raw, i, i+1)
			i--
		} else {
			src, err = editValue(src, child, raw[i], old[i], next[i])
		}
		if err != nil {
			return "", err
		}
	}
	return src, nil
}

// valueAt parses src and returns the value at path; an array segment is a
// zero-based index.
func valueAt(src string, path []string) (any, error) {
	cur, err := pure.LoadsStrict(src)
	if err != nil {
		return nil, err
	}
	for _, seg := range path {
		switch node := cur.(type) {
		case map[string]any:
			cur = node[seg]
		case []any:
			i, convErr := strconv.Atoi(seg)
			if convErr != nil || i < 0 || i >= len(node) {
				return nil, errEditShape
			}
			cur = node[i]
		default:
			return nil, errEditShape
		}
	}
	return cur, nil
}

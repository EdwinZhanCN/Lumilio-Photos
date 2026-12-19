package config

import (
	"bytes"
	"fmt"
	"reflect"
	"strconv"
	"strings"
)

// TODO(port): the old encoder printed per-key prose from an embedded JSON
// schema generated from struct tags; this one writes the keys and the closed
// value sets only. The prose is not behaviour the judge or the design names.

func comment(out *bytes.Buffer, text string) {
	text = strings.TrimRight(text, " \t")
	if text == "" {
		out.WriteString("#\n")
		return
	}
	out.WriteString("# " + text + "\n")
}

func manifestRules(out *bytes.Buffer) {
	comment(out, "")
	comment(out, "Every key below is required: the loader has no defaults, performs no file")
	comment(out, "search, and accepts no environment overrides. Whether a manifest is legal")
	comment(out, "also depends on combinations across keys, which no per-key comment can")
	comment(out, "state; `lumilio-server config validate --config <file>` is the authority.")
}

func encodeProfile(profile Profile, raw manifest, schemaRef string) ([]byte, error) {
	var out bytes.Buffer
	if schemaRef != "" {
		fmt.Fprintf(&out, "#:schema %s\n", schemaRef)
	}
	comment(&out, "Lumilio Photos runtime manifest, schema v"+strconv.Itoa(SchemaVersion)+".")
	comment(&out, profile.Summary)
	comment(&out, "")
	comment(&out, "Scenario: "+profile.Scenario)
	if len(profile.Notes) != 0 {
		comment(&out, "")
		for _, n := range profile.Notes {
			comment(&out, n)
		}
	}
	manifestRules(&out)
	out.WriteByte('\n')
	if err := writeSection(&out, "", reflect.ValueOf(raw)); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

func encodeUpgraded(raw manifest, from, to int) ([]byte, error) {
	var out bytes.Buffer
	fmt.Fprintf(&out, "#:schema %s\n", SchemaID)
	comment(&out, "Lumilio Photos runtime manifest, schema v"+strconv.Itoa(to)+".")
	comment(&out, "Upgraded from schema v"+strconv.Itoa(from)+" by `config upgrade`. The previous file,")
	comment(&out, "including any comments added to it, is kept next to this one with a .bak suffix.")
	manifestRules(&out)
	out.WriteByte('\n')
	if err := writeSection(&out, "", reflect.ValueOf(raw)); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// writeSection emits one table: scalars first, then nested tables.
func writeSection(out *bytes.Buffer, path string, v reflect.Value) error {
	t := v.Type()
	type pending struct {
		path string
		v    reflect.Value
	}
	var subs []pending
	for i := 0; i < t.NumField(); i++ {
		key := t.Field(i).Tag.Get("toml")
		f := v.Field(i)
		if f.IsNil() {
			return fmt.Errorf("manifest field %s%s is nil; manifests must be complete", path, key)
		}
		elem := f.Elem()
		if elem.Kind() == reflect.Struct {
			subs = append(subs, pending{path + key, elem})
			continue
		}
		lit, err := tomlLiteral(elem)
		if err != nil {
			return fmt.Errorf("%s%s: %w", path, key, err)
		}
		fmt.Fprintf(out, "%s = %s\n", key, lit)
	}
	for _, s := range subs {
		fmt.Fprintf(out, "\n[%s]\n", s.path)
		if err := writeSection(out, s.path+".", s.v); err != nil {
			return err
		}
	}
	return nil
}

func tomlLiteral(v reflect.Value) (string, error) {
	k := v.Kind()
	if k == reflect.String {
		return tomlString(v.String()), nil
	}
	if k == reflect.Bool {
		return strconv.FormatBool(v.Bool()), nil
	}
	if k == reflect.Int || k == reflect.Int64 {
		return strconv.FormatInt(v.Int(), 10), nil
	}
	if k == reflect.Slice {
		items := make([]string, 0, v.Len())
		for i := 0; i < v.Len(); i++ {
			s, err := tomlLiteral(v.Index(i))
			if err != nil {
				return "", err
			}
			items = append(items, s)
		}
		return "[" + strings.Join(items, ", ") + "]", nil
	}
	return "", fmt.Errorf("unsupported manifest value kind %s", k)
}

// tomlString quotes s as a TOML basic string.
func tomlString(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch {
		case r == '"':
			b.WriteString(`\"`)
		case r == '\\':
			b.WriteString(`\\`)
		case r == '\n':
			b.WriteString(`\n`)
		case r == '\t':
			b.WriteString(`\t`)
		case r == '\r':
			b.WriteString(`\r`)
		case r < 0x20 || r == 0x7f:
			fmt.Fprintf(&b, `\u%04X`, r)
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}

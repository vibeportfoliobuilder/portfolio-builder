package models

// jsonc.go - minimal edits to a JSON-with-comments file (opencode.jsonc): find the top-level keys,
// replace one value or insert one entry, and leave every other byte (comments, layout) as it is.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v4"
)

// entry is one top-level "key": value of the root object, as byte offsets into the text.
type entry struct {
	Key                  string
	ValStart, ValEnd     int // the value, without the comments and spaces around it
	CommaAfter, LineFrom int // offset just past the comma after the value (-1: none); start of the key's line
}

// topLevel finds the root object's entries and the offset of its closing brace.
func topLevel(src string) ([]entry, int, error) {
	var out []entry
	depth, i := 0, 0
	var cur *entry
	expectKey := false
	skip := func() { // spaces and comments
		for i < len(src) {
			switch {
			case src[i] == ' ' || src[i] == '\t' || src[i] == '\n' || src[i] == '\r':
				i++
			case strings.HasPrefix(src[i:], "//"):
				for i < len(src) && src[i] != '\n' {
					i++
				}
			case strings.HasPrefix(src[i:], "/*"):
				j := strings.Index(src[i+2:], "*/")
				if j < 0 {
					i = len(src)
				} else {
					i += j + 4
				}
			default:
				return
			}
		}
	}
	str := func() (string, error) { // a string at i; i moves past it
		j := i + 1
		for j < len(src) && src[j] != '"' {
			if src[j] == '\\' {
				j++
			}
			j++
		}
		if j >= len(src) {
			return "", fmt.Errorf("unterminated string at byte %d", i)
		}
		s, err := strconv.Unquote(src[i : j+1])
		i = j + 1
		return s, err
	}
	lastEnd := 0
	for {
		skip()
		if i >= len(src) {
			return nil, 0, fmt.Errorf("no closing brace")
		}
		c := src[i]
		switch {
		case c == '"':
			start := i
			s, err := str()
			if err != nil {
				return nil, 0, err
			}
			if depth == 1 && expectKey {
				line := strings.LastIndexByte(src[:start], '\n') + 1
				out = append(out, entry{Key: s, ValStart: -1, CommaAfter: -1, LineFrom: line})
				cur = &out[len(out)-1]
				expectKey = false
				continue
			}
			lastEnd = i
		case c == ':':
			i++
			if depth == 1 && cur != nil && cur.ValStart < 0 {
				skip()
				cur.ValStart = i
			}
			continue
		case c == '{' || c == '[':
			depth++
			i++
			if depth == 1 {
				expectKey = true
			}
			continue
		case c == '}' || c == ']':
			if depth == 1 {
				if cur != nil && cur.ValEnd == 0 {
					cur.ValEnd = lastEnd
				}
				return out, i, nil
			}
			depth--
			i++
			lastEnd = i
			continue
		case c == ',':
			if depth == 1 && cur != nil {
				if cur.ValEnd == 0 {
					cur.ValEnd = lastEnd
				}
				cur.CommaAfter = i + 1
				expectKey = true
			}
			i++
			continue
		default: // a number, true, false, null
			for i < len(src) && !strings.ContainsRune(" \t\r\n,]}/", rune(src[i])) {
				i++
			}
			lastEnd = i
			continue
		}
	}
}

// jv is a JSON value that keeps its keys in order.
type jv struct {
	obj  []jkv
	arr  []*jv
	raw  string // a scalar's JSON text
	kind byte   // 'o', 'a' or 's'
}

type jkv struct {
	k string
	v *jv
}

func (v *jv) get(k string) *jv {
	for _, e := range v.obj {
		if e.k == k {
			return e.v
		}
	}
	return nil
}

// child returns the object under k, adding it (or replacing a non-object) when needed.
func (v *jv) child(k string) *jv {
	if c := v.get(k); c != nil && c.kind == 'o' {
		return c
	}
	c := &jv{kind: 'o'}
	v.set(k, c)
	return c
}

func (v *jv) set(k string, x *jv) {
	for i, e := range v.obj {
		if e.k == k {
			v.obj[i].v = x
			return
		}
	}
	v.obj = append(v.obj, jkv{k, x})
}

// stripJSONC drops comments and trailing commas, so encoding/json can read the text.
func stripJSONC(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		switch {
		case s[i] == '"':
			j := i + 1
			for j < len(s) && s[j] != '"' {
				if s[j] == '\\' {
					j++
				}
				j++
			}
			b.WriteString(s[i:min(j+1, len(s))])
			i = j
		case strings.HasPrefix(s[i:], "//"):
			for i < len(s) && s[i] != '\n' {
				i++
			}
			b.WriteByte('\n')
		case strings.HasPrefix(s[i:], "/*"):
			j := strings.Index(s[i+2:], "*/")
			if j < 0 {
				return b.String()
			}
			i += j + 3
		case s[i] == ',':
			k := i + 1
			for k < len(s) && strings.ContainsRune(" \t\r\n", rune(s[k])) {
				k++
			}
			if k < len(s) && (s[k] == '}' || s[k] == ']') {
				continue
			}
			b.WriteByte(',')
		default:
			b.WriteByte(s[i])
		}
	}
	return b.String()
}

// parseJV reads one JSONC value in order.
func parseJV(s string) (*jv, error) {
	dec := json.NewDecoder(strings.NewReader(stripJSONC(s)))
	dec.UseNumber()
	var read func() (*jv, error)
	read = func() (*jv, error) {
		t, err := dec.Token()
		if err != nil {
			return nil, err
		}
		switch t := t.(type) {
		case json.Delim:
			if t == '{' {
				v := &jv{kind: 'o'}
				for dec.More() {
					kt, err := dec.Token()
					if err != nil {
						return nil, err
					}
					c, err := read()
					if err != nil {
						return nil, err
					}
					v.obj = append(v.obj, jkv{kt.(string), c})
				}
				_, err := dec.Token()
				return v, err
			}
			v := &jv{kind: 'a'}
			for dec.More() {
				c, err := read()
				if err != nil {
					return nil, err
				}
				v.arr = append(v.arr, c)
			}
			_, err := dec.Token()
			return v, err
		default:
			b, err := json.Marshal(t)
			return &jv{kind: 's', raw: string(b)}, err
		}
	}
	return read()
}

// fromYAML turns a YAML node (a provider routing block) into a JSON value, keys in order.
func fromYAML(n *yaml.Node) (*jv, error) {
	switch n.Kind {
	case yaml.DocumentNode:
		return fromYAML(n.Content[0])
	case yaml.AliasNode:
		return fromYAML(n.Alias)
	case yaml.MappingNode:
		v := &jv{kind: 'o'}
		for i := 0; i+1 < len(n.Content); i += 2 {
			c, err := fromYAML(n.Content[i+1])
			if err != nil {
				return nil, err
			}
			v.obj = append(v.obj, jkv{n.Content[i].Value, c})
		}
		return v, nil
	case yaml.SequenceNode:
		v := &jv{kind: 'a'}
		for _, e := range n.Content {
			c, err := fromYAML(e)
			if err != nil {
				return nil, err
			}
			v.arr = append(v.arr, c)
		}
		return v, nil
	}
	var x any
	if err := n.Decode(&x); err != nil {
		return nil, err
	}
	b, err := json.Marshal(x)
	return &jv{kind: 's', raw: string(b)}, err
}

func jstr(s string) *jv {
	b, _ := json.Marshal(s)
	return &jv{kind: 's', raw: string(b)}
}

func jnum(n int) *jv { return &jv{kind: 's', raw: strconv.Itoa(n)} }

// render writes v with two-space indents, starting at indent; an object or list of scalars that
// fits in 100 columns stays on one line.
func (v *jv) render(indent string) string {
	if v.kind == 's' {
		return v.raw
	}
	if line := v.flat(); line != "" && len(indent)+len(line) <= 100 {
		return line
	}
	var b bytes.Buffer
	in := indent + "  "
	if v.kind == 'a' {
		b.WriteString("[\n")
		for i, e := range v.arr {
			b.WriteString(in + e.render(in))
			if i < len(v.arr)-1 {
				b.WriteString(",")
			}
			b.WriteString("\n")
		}
		b.WriteString(indent + "]")
		return b.String()
	}
	b.WriteString("{\n")
	for i, e := range v.obj {
		b.WriteString(in + jstr(e.k).raw + ": " + e.v.render(in))
		if i < len(v.obj)-1 {
			b.WriteString(",")
		}
		b.WriteString("\n")
	}
	b.WriteString(indent + "}")
	return b.String()
}

// flat is v on one line when it holds no object or list of objects nested two deep, else "".
func (v *jv) flat() string {
	var parts []string
	for _, e := range v.arr {
		if e.kind == 'o' {
			return ""
		}
		if e.kind == 'a' {
			parts = append(parts, e.flat())
		} else {
			parts = append(parts, e.raw)
		}
	}
	for _, e := range v.obj {
		switch e.v.kind {
		case 'o':
			return ""
		case 'a':
			f := e.v.flat()
			if f == "" {
				return ""
			}
			parts = append(parts, jstr(e.k).raw+": "+f)
		default:
			parts = append(parts, jstr(e.k).raw+": "+e.v.raw)
		}
	}
	if v.kind == 'a' {
		return "[" + strings.Join(parts, ", ") + "]"
	}
	if len(parts) == 0 {
		return "{}"
	}
	return "{ " + strings.Join(parts, ", ") + " }"
}

// setTop sets a top-level key to the rendered value: the value is replaced in place when the key
// exists, else a new entry (with its comment lines) goes after the entry named after, or first.
func setTop(src, key, value string, comment []string, after ...string) (string, error) {
	ents, closing, err := topLevel(src)
	if err != nil {
		return "", err
	}
	for _, e := range ents {
		if e.Key == key {
			return src[:e.ValStart] + value + src[e.ValEnd:], nil
		}
	}
	var lines strings.Builder
	for _, c := range comment {
		lines.WriteString("\n  // " + c)
	}
	newEntry := lines.String() + "\n  " + jstr(key).raw + ": " + value
	var at *entry
	for _, a := range after {
		for k := range ents {
			if ents[k].Key == a {
				at = &ents[k]
			}
		}
		if at != nil {
			break
		}
	}
	switch {
	case at != nil && at.CommaAfter > 0:
		return src[:at.CommaAfter] + newEntry + "," + src[at.CommaAfter:], nil
	case at != nil:
		return src[:at.ValEnd] + "," + newEntry + src[at.ValEnd:], nil
	case len(ents) > 0:
		open := strings.IndexByte(src, '{') + 1
		return src[:open] + newEntry + "," + src[open:], nil
	default:
		return src[:closing] + newEntry[1:] + "\n" + src[closing:], nil
	}
}

// topValue is the text of a top-level key's value, "" when absent.
func topValue(src, key string) (string, error) {
	ents, _, err := topLevel(src)
	if err != nil {
		return "", err
	}
	for _, e := range ents {
		if e.Key == key {
			return src[e.ValStart:e.ValEnd], nil
		}
	}
	return "", nil
}

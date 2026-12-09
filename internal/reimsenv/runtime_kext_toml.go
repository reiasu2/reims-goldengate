package reimsenv

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

type tomlKind uint8

const (
	tomlValue tomlKind = iota
	tomlStringValue
	tomlImplicitTable
	tomlDottedTable
	tomlHeaderTable
	tomlArrayTable
)

type tomlTable map[string]tomlNode

// Metadata values are syntax-checked. Only strings and document tables are projected.
type tomlNode struct {
	kind   tomlKind
	text   string
	table  tomlTable
	tables []tomlTable
}

type tomlParser struct {
	text string
	pos  int
}

func parseKextTOML(text string) (tomlTable, error) {
	if !utf8.ValidString(text) {
		return nil, fmt.Errorf("TOML is not valid UTF-8")
	}
	p := tomlParser{text: strings.ReplaceAll(text, "\r\n", "\n")}
	doc := make(tomlTable)
	return doc, p.document(doc)
}

func (p *tomlParser) document(doc tomlTable) error {
	current := doc
	for {
		if err := p.space(true); err != nil {
			return err
		}
		if p.pos == len(p.text) {
			return nil
		}
		if p.take("[") {
			array := p.take("[")
			key, err := p.key()
			if err != nil {
				return err
			}
			if !p.take("]") || array && !p.take("]") {
				return p.fail("unterminated table header")
			}
			current, err = p.header(doc, key, array)
			if err != nil {
				return err
			}
		} else if err := p.assignment(current, 0); err != nil {
			return err
		}
		if err := p.space(false); err != nil {
			return err
		}
		if p.pos < len(p.text) && !p.take("\n") {
			return p.fail("expected end of statement")
		}
	}
}

func (p *tomlParser) fail(message string) error {
	return fmt.Errorf("TOML line %d: %s", 1+strings.Count(p.text[:p.pos], "\n"), message)
}

func (p *tomlParser) peek() byte {
	if p.pos == len(p.text) {
		return 0
	}
	return p.text[p.pos]
}

func (p *tomlParser) take(text string) bool {
	if !strings.HasPrefix(p.text[p.pos:], text) {
		return false
	}
	p.pos += len(text)
	return true
}

func (p *tomlParser) horizontal() {
	for p.peek() == ' ' || p.peek() == '\t' {
		p.pos++
	}
}

func (p *tomlParser) space(lines bool) error {
	for {
		p.horizontal()
		if p.take("#") {
			for p.pos < len(p.text) && p.peek() != '\n' {
				if tomlControl(p.peek()) {
					return p.fail("invalid character in comment")
				}
				p.pos++
			}
		}
		if !lines || !p.take("\n") {
			return nil
		}
	}
}

func tomlControl(c byte) bool { return c < ' ' && c != '\t' || c == 0x7f }

func (p *tomlParser) key() ([]string, error) {
	var parts []string
	for {
		p.horizontal()
		start := p.pos
		if c := p.peek(); c == '"' || c == '\'' {
			key, err := p.quoted(false)
			if err != nil {
				return nil, fmt.Errorf("invalid kext key: %w", err)
			}
			parts = append(parts, key)
		} else {
			for c := p.peek(); c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' || c == '-'; c = p.peek() {
				p.pos++
			}
			if p.pos == start {
				return nil, p.fail("invalid kext key")
			}
			parts = append(parts, p.text[start:p.pos])
		}
		p.horizontal()
		if !p.take(".") {
			return parts, nil
		}
	}
}

func (p *tomlParser) header(table tomlTable, key []string, array bool) (tomlTable, error) {
	for _, part := range key[:len(key)-1] {
		node, ok := table[part]
		switch {
		case !ok:
			node = tomlNode{kind: tomlImplicitTable, table: make(tomlTable)}
			table[part] = node
		case node.kind == tomlArrayTable:
			table = node.tables[len(node.tables)-1]
			continue
		case node.table == nil:
			return nil, p.fail(fmt.Sprintf("table conflicts with kext setting %q", part))
		}
		table = node.table
	}
	last := key[len(key)-1]
	node, exists := table[last]
	if array && (!exists || node.kind == tomlArrayTable) {
		item := make(tomlTable)
		table[last] = tomlNode{kind: tomlArrayTable, tables: append(node.tables, item)}
		return item, nil
	}
	if exists && (array || node.kind != tomlImplicitTable) {
		return nil, p.fail(fmt.Sprintf("duplicate kext setting %q", last))
	}
	if !exists {
		node.table = make(tomlTable)
	}
	node.kind = tomlHeaderTable
	table[last] = node
	return node.table, nil
}

func (p *tomlParser) assignment(table tomlTable, depth int) error {
	key, err := p.key()
	if err != nil {
		return err
	}
	if !p.take("=") {
		return p.fail("expected '=' after key")
	}
	value, err := p.value(depth)
	if err != nil {
		return err
	}
	for _, part := range key[:len(key)-1] {
		node, ok := table[part]
		if ok && node.kind != tomlDottedTable && node.kind != tomlImplicitTable {
			return p.fail(fmt.Sprintf("duplicate kext setting %q", part))
		}
		if !ok {
			node.table = make(tomlTable)
		}
		node.kind = tomlDottedTable
		table[part] = node
		table = node.table
	}
	last := key[len(key)-1]
	if _, exists := table[last]; exists {
		return p.fail(fmt.Sprintf("duplicate kext setting %q", last))
	}
	table[last] = value
	return nil
}

func (p *tomlParser) value(depth int) (tomlNode, error) {
	if depth == 1000 {
		return tomlNode{}, p.fail("value nesting is too deep")
	}
	p.horizontal()
	switch p.peek() {
	case '"', '\'':
		text, err := p.quoted(true)
		return tomlNode{kind: tomlStringValue, text: text}, err
	case '[':
		p.pos++
		for {
			if err := p.space(true); err != nil {
				return tomlNode{}, err
			}
			if p.take("]") {
				return tomlNode{}, nil
			}
			if _, err := p.value(depth + 1); err != nil {
				return tomlNode{}, err
			}
			if err := p.space(true); err != nil {
				return tomlNode{}, err
			}
			if p.take("]") {
				return tomlNode{}, nil
			}
			if !p.take(",") {
				return tomlNode{}, p.fail("expected ',' or ']' in array")
			}
		}
	case '{':
		p.pos++
		p.horizontal()
		if p.take("}") {
			return tomlNode{}, nil
		}
		table := make(tomlTable)
		for {
			if err := p.assignment(table, depth+1); err != nil {
				return tomlNode{}, err
			}
			p.horizontal()
			if p.take("}") {
				return tomlNode{}, nil
			}
			if !p.take(",") {
				return tomlNode{}, p.fail("expected ',' or '}' in inline table")
			}
		}
	default:
		start := p.pos
		for p.pos < len(p.text) && !strings.ContainsRune(" \t\n#]},", rune(p.peek())) {
			p.pos++
		}
		if p.pos-start == len("2006-01-02") && hasTOMLTimePrefix(p.text[p.pos:]) {
			p.pos++
			for p.pos < len(p.text) && !strings.ContainsRune(" \t\n#]},", rune(p.peek())) {
				p.pos++
			}
		}
		if !validTOMLScalar(p.text[start:p.pos]) {
			return tomlNode{}, p.fail(fmt.Sprintf("invalid value %q", p.text[start:p.pos]))
		}
		return tomlNode{}, nil
	}
}

func (p *tomlParser) quoted(allowMultiline bool) (string, error) {
	quote := p.text[p.pos : p.pos+1]
	p.pos++
	multiline := allowMultiline && p.take(quote+quote)
	if multiline {
		p.take("\n")
	}
	var out strings.Builder
	for p.pos < len(p.text) {
		if p.take(quote) {
			if !multiline {
				return out.String(), nil
			}
			if p.take(quote + quote) {
				for range 2 {
					if p.take(quote) {
						out.WriteString(quote)
					}
				}
				return out.String(), nil
			}
			out.WriteString(quote)
			continue
		}
		c := p.peek()
		p.pos++
		if tomlControl(c) && !(multiline && c == '\n') {
			return "", p.fail("invalid character in string")
		}
		if quote == "\"" && c == '\\' {
			if multiline && (p.peek() == '\n' || p.peek() == ' ' || p.peek() == '\t') {
				p.horizontal()
				if !p.take("\n") {
					return "", p.fail("invalid multiline string continuation")
				}
				for p.horizontal(); p.take("\n"); p.horizontal() {
				}
				continue
			}
			escape := p.peek()
			if index := strings.IndexByte("btnfr\"\\", escape); index >= 0 {
				out.WriteByte("\b\t\n\f\r\"\\"[index])
				p.pos++
				continue
			}
			if escape == 'u' || escape == 'U' {
				n := 4
				if escape == 'U' {
					n = 8
				}
				end := p.pos + 1 + n
				if end <= len(p.text) {
					digits := p.text[p.pos+1 : end]
					value, err := strconv.ParseUint(digits, 16, 32)
					if err == nil && strings.Trim(digits, "0123456789abcdefABCDEF") == "" && utf8.ValidRune(rune(value)) {
						out.WriteRune(rune(value))
						p.pos = end
						continue
					}
				}
			}
			return "", p.fail("invalid string escape")
		}
		out.WriteByte(c)
	}
	return "", p.fail("unterminated string")
}

var (
	tomlInteger  = regexp.MustCompile(`^(?:[+-]?(?:0|[1-9](?:_?[0-9])*)|0x[0-9a-fA-F](?:_?[0-9a-fA-F])*|0o[0-7](?:_?[0-7])*|0b[01](?:_?[01])*)$`)
	tomlFloat    = regexp.MustCompile(`^[+-]?(?:0|[1-9](?:_?[0-9])*)(?:\.[0-9](?:_?[0-9])*(?:[eE][+-]?[0-9](?:_?[0-9])*)?|[eE][+-]?[0-9](?:_?[0-9])*)$`)
	tomlDateTime = regexp.MustCompile(`^(?:[0-9]{4}-[0-9]{2}-[0-9]{2})(?:[Tt ](?:[01][0-9]|2[0-3]):[0-5][0-9]:[0-5][0-9](?:\.[0-9]+)?(?:[Zz]|[+-](?:[01][0-9]|2[0-3]):[0-5][0-9])?)?$`)
	tomlTime     = regexp.MustCompile(`^(?:[01][0-9]|2[0-3]):[0-5][0-9]:[0-5][0-9](?:\.[0-9]+)?$`)
)

func hasTOMLTimePrefix(text string) bool {
	if len(text) < len(" 00:00:00") || text[0] != ' ' || text[3] != ':' || text[6] != ':' {
		return false
	}
	for _, i := range []int{1, 2, 4, 5, 7, 8} {
		if text[i] < '0' || text[i] > '9' {
			return false
		}
	}
	return true
}

func validTOMLScalar(text string) bool {
	switch text {
	case "true", "false", "inf", "+inf", "-inf", "nan", "+nan", "-nan":
		return true
	}
	if tomlInteger.MatchString(text) {
		_, err := strconv.ParseInt(text, 0, 64)
		return err == nil
	}
	if tomlFloat.MatchString(text) || tomlTime.MatchString(text) {
		return true
	}
	if tomlDateTime.MatchString(text) {
		_, err := time.Parse(time.DateOnly, text[:len(time.DateOnly)])
		return err == nil
	}
	return false
}

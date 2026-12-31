package ai

import (
	"encoding/json"
	"strconv"
	"strings"
	"unicode/utf8"
)

// parsePythonLiteral decodes the Python-style literals small local models emit
// for a dict or list: single-quoted strings, True/False/None, trailing commas,
// tuples, and bare identifiers used as keys or text.
func parsePythonLiteral(text string) (any, bool) {
	parser := pythonLiteralParser{source: text}
	parser.skipSpace()
	value, ok := parser.parseValue()
	if !ok {
		return nil, false
	}
	parser.skipSpace()
	if parser.pos != len(parser.source) {
		return nil, false
	}
	return value, true
}

type pythonLiteralParser struct {
	source string
	pos    int
}

func (p *pythonLiteralParser) skipSpace() {
	for p.pos < len(p.source) {
		switch p.source[p.pos] {
		case ' ', '\t', '\n', '\r':
			p.pos++
		default:
			return
		}
	}
}

func (p *pythonLiteralParser) parseValue() (any, bool) {
	p.skipSpace()
	if p.pos >= len(p.source) {
		return nil, false
	}
	switch p.source[p.pos] {
	case '{':
		return p.parseDict()
	case '[':
		return p.parseSequence(']')
	case '(':
		return p.parseSequence(')')
	case '\'', '"':
		return p.parseString()
	default:
		return p.parseBare()
	}
}

func (p *pythonLiteralParser) parseDict() (any, bool) {
	p.pos++ // consume {
	object := make(map[string]any)
	for {
		p.skipSpace()
		if p.pos >= len(p.source) {
			return nil, false
		}
		if p.source[p.pos] == '}' {
			p.pos++
			return object, true
		}
		keyValue, ok := p.parseValue()
		if !ok {
			return nil, false
		}
		key := memoryScalarText(keyValue)
		p.skipSpace()
		if p.pos >= len(p.source) || p.source[p.pos] != ':' {
			return nil, false
		}
		p.pos++
		value, ok := p.parseValue()
		if !ok {
			return nil, false
		}
		object[key] = value
		p.skipSpace()
		if p.pos >= len(p.source) {
			return nil, false
		}
		switch p.source[p.pos] {
		case ',':
			p.pos++
		case '}':
			p.pos++
			return object, true
		default:
			return nil, false
		}
	}
}

func (p *pythonLiteralParser) parseSequence(closing byte) (any, bool) {
	p.pos++ // consume the opening bracket
	items := make([]any, 0)
	for {
		p.skipSpace()
		if p.pos >= len(p.source) {
			return nil, false
		}
		if p.source[p.pos] == closing {
			p.pos++
			return items, true
		}
		value, ok := p.parseValue()
		if !ok {
			return nil, false
		}
		items = append(items, value)
		p.skipSpace()
		if p.pos >= len(p.source) {
			return nil, false
		}
		switch p.source[p.pos] {
		case ',':
			p.pos++
		case closing:
			p.pos++
			return items, true
		default:
			return nil, false
		}
	}
}

func (p *pythonLiteralParser) parseString() (any, bool) {
	quote := p.source[p.pos]
	delimiter := strings.Repeat(string(quote), 3)
	triple := strings.HasPrefix(p.source[p.pos:], delimiter)
	if triple {
		p.pos += len(delimiter)
	} else {
		p.pos++
	}
	var builder strings.Builder
	for p.pos < len(p.source) {
		if triple && strings.HasPrefix(p.source[p.pos:], delimiter) {
			p.pos += len(delimiter)
			return builder.String(), true
		}
		char := p.source[p.pos]
		if !triple && char == quote {
			p.pos++
			return builder.String(), true
		}
		if char == '\\' {
			p.pos++
			if p.pos >= len(p.source) {
				return nil, false
			}
			p.writeEscape(&builder)
			continue
		}
		if !triple && (char == '\n' || char == '\r') {
			return nil, false
		}
		r, size := utf8.DecodeRuneInString(p.source[p.pos:])
		builder.WriteRune(r)
		p.pos += size
	}
	return nil, false
}

func (p *pythonLiteralParser) writeEscape(builder *strings.Builder) {
	char := p.source[p.pos]
	p.pos++
	switch char {
	case 'n':
		builder.WriteByte('\n')
	case 't':
		builder.WriteByte('\t')
	case 'r':
		builder.WriteByte('\r')
	case 'b':
		builder.WriteByte('\b')
	case 'f':
		builder.WriteByte('\f')
	case 'u':
		if p.pos+4 <= len(p.source) {
			if code, err := strconv.ParseUint(p.source[p.pos:p.pos+4], 16, 32); err == nil {
				builder.WriteRune(rune(code))
				p.pos += 4
				return
			}
		}
		builder.WriteRune('u')
	case 'x':
		if p.pos+2 <= len(p.source) {
			if code, err := strconv.ParseUint(p.source[p.pos:p.pos+2], 16, 32); err == nil {
				builder.WriteRune(rune(code))
				p.pos += 2
				return
			}
		}
		builder.WriteRune('x')
	default:
		r, size := utf8.DecodeRuneInString(p.source[p.pos-1:])
		builder.WriteRune(r)
		p.pos += size - 1
	}
}

func (p *pythonLiteralParser) parseBare() (any, bool) {
	start := p.pos
	for p.pos < len(p.source) && !isPythonDelimiter(p.source[p.pos]) {
		p.pos++
	}
	token := p.source[start:p.pos]
	if token == "" {
		return nil, false
	}
	switch strings.ToLower(token) {
	case "true":
		return true, true
	case "false":
		return false, true
	case "none", "null", "nil":
		return nil, true
	}
	if _, err := strconv.ParseFloat(token, 64); err == nil {
		return json.Number(token), true
	}
	return token, true
}

func isPythonDelimiter(char byte) bool {
	switch char {
	case ',', '}', ']', ')', ':', ' ', '\t', '\n', '\r':
		return true
	default:
		return false
	}
}

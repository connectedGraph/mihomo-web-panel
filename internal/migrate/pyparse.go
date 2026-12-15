package migrate

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode"
)

// parsePythonAssignments statically parses top-level KEY = VALUE assignments from a Python config file
// without invoking Python or evaluating arbitrary code.
func parsePythonAssignments(src string) (map[string]any, []string) {
	p := &pyParser{
		src:  strings.ReplaceAll(src, "\r\n", "\n"),
		env:  make(map[string]any),
		warn: nil,
	}
	p.parseFile()
	return p.env, p.warn
}

type pyParser struct {
	src  string
	pos  int
	env  map[string]any
	warn []string
}

func (p *pyParser) parseFile() {
	for p.pos < len(p.src) {
		p.skipSpaceAndComments()
		if p.pos >= len(p.src) {
			break
		}

		// Ignore imports cleanly.
		if p.hasKeyword("import") || p.hasKeyword("from") {
			p.skipLine()
			continue
		}

		ident := p.readIdentPath()
		if ident == "" || strings.Contains(ident, ".") {
			p.skipBalancedStatement()
			continue
		}

		p.skipHorizontalSpace()
		if p.pos >= len(p.src) || p.src[p.pos] != '=' {
			p.skipBalancedStatement()
			continue
		}
		p.pos++ // skip '='

		val, err := p.parseExpr()
		if err != nil {
			p.warn = append(p.warn, fmt.Sprintf("skipped non-static assignment %s: %v", ident, err))
			p.skipBalancedStatement()
			continue
		}
		p.env[ident] = val
		p.skipHorizontalSpace()
		if p.pos < len(p.src) && p.src[p.pos] == ';' {
			p.pos++
		}
	}
}

func (p *pyParser) hasKeyword(kw string) bool {
	if !strings.HasPrefix(p.src[p.pos:], kw) {
		return false
	}
	next := p.pos + len(kw)
	return next < len(p.src) && (p.src[next] == ' ' || p.src[next] == '\t')
}

func (p *pyParser) skipLine() {
	for p.pos < len(p.src) && p.src[p.pos] != '\n' {
		p.pos++
	}
	if p.pos < len(p.src) {
		p.pos++
	}
}

func (p *pyParser) skipSpaceAndComments() {
	for p.pos < len(p.src) {
		ch := p.src[p.pos]
		if ch == ' ' || ch == '\t' || ch == '\n' || ch == '\r' {
			p.pos++
			continue
		}
		if ch == '#' {
			p.skipLine()
			continue
		}
		break
	}
}

func (p *pyParser) skipHorizontalSpace() {
	for p.pos < len(p.src) {
		ch := p.src[p.pos]
		if ch == ' ' || ch == '\t' {
			p.pos++
			continue
		}
		if ch == '\\' && p.pos+1 < len(p.src) && p.src[p.pos+1] == '\n' {
			p.pos += 2
			continue
		}
		break
	}
}

func (p *pyParser) skipBalancedStatement() {
	depth := 0
	for p.pos < len(p.src) {
		ch := p.src[p.pos]
		switch ch {
		case '\'', '"':
			_, _ = p.readString()
			continue
		case '#':
			p.skipLine()
			if depth == 0 {
				return
			}
			continue
		case '(', '[', '{':
			depth++
		case ')', ']', '}':
			if depth > 0 {
				depth--
			}
		case '\n':
			if depth == 0 {
				p.pos++
				return
			}
		}
		p.pos++
	}
}

func (p *pyParser) readIdentPath() string {
	start := p.pos
	for p.pos < len(p.src) {
		r := rune(p.src[p.pos])
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || (p.pos > start && r == '.') {
			p.pos++
			continue
		}
		break
	}
	if p.pos == start || unicode.IsDigit(rune(p.src[start])) {
		return ""
	}
	return strings.TrimSuffix(p.src[start:p.pos], ".")
}

func (p *pyParser) parseExpr() (any, error) {
	left, err := p.parseAtom()
	if err != nil {
		return nil, err
	}

	// Support '+' concatenation for static strings/lists across lines inside brackets.
	for {
		save := p.pos
		p.skipHorizontalSpace()
		if p.pos < len(p.src) && p.src[p.pos] == '+' {
			p.pos++
			p.skipSpaceAndComments()
			right, err := p.parseAtom()
			if err != nil {
				return nil, err
			}
			if ls, lok := left.(string); lok {
				if rs, rok := right.(string); rok {
					left = ls + rs
					continue
				}
			}
			return nil, fmt.Errorf("unsupported '+' operands %T + %T", left, right)
		}
		p.pos = save
		break
	}
	return left, nil
}

func (p *pyParser) parseAtom() (any, error) {
	p.skipSpaceAndComments()
	if p.pos >= len(p.src) {
		return nil, fmt.Errorf("unexpected EOF")
	}

	ch := p.src[p.pos]

	// Raw prefix r'...' or r"..."
	if (ch == 'r' || ch == 'R') && p.pos+1 < len(p.src) && (p.src[p.pos+1] == '\'' || p.src[p.pos+1] == '"') {
		return p.readString()
	}

	switch ch {
	case '\'', '"':
		return p.readConcatStrings()
	case '[':
		return p.parseSeq('[', ']')
	case '(':
		return p.parseParenOrTuple()
	case '{':
		return p.parseDict()
	case '-', '0', '1', '2', '3', '4', '5', '6', '7', '8', '9':
		return p.readNumber()
	}

	ident := p.readIdentPath()
	if ident == "" {
		return nil, fmt.Errorf("unexpected token %q", p.src[p.pos])
	}

	p.skipHorizontalSpace()
	if p.pos < len(p.src) && p.src[p.pos] == '(' {
		return p.parseSafeCall(ident)
	}

	switch ident {
	case "True":
		return true, nil
	case "False":
		return false, nil
	case "None":
		return nil, nil
	default:
		if v, ok := p.env[ident]; ok {
			return v, nil
		}
		return nil, fmt.Errorf("unresolved identifier %q", ident)
	}
}

func (p *pyParser) readConcatStrings() (string, error) {
	var sb strings.Builder
	for {
		s, err := p.readString()
		if err != nil {
			return "", err
		}
		sb.WriteString(s)

		save := p.pos
		p.skipSpaceAndComments()
		if p.pos < len(p.src) {
			next := p.src[p.pos]
			if next == '\'' || next == '"' || ((next == 'r' || next == 'R') && p.pos+1 < len(p.src) && (p.src[p.pos+1] == '\'' || p.src[p.pos+1] == '"')) {
				continue
			}
		}
		p.pos = save
		break
	}
	return sb.String(), nil
}

func (p *pyParser) readString() (string, error) {
	raw := false
	if p.pos < len(p.src) && (p.src[p.pos] == 'r' || p.src[p.pos] == 'R') {
		raw = true
		p.pos++
	}
	if p.pos >= len(p.src) || (p.src[p.pos] != '\'' && p.src[p.pos] != '"') {
		return "", fmt.Errorf("expected string quote")
	}
	quote := p.src[p.pos]
	triple := false
	if p.pos+2 < len(p.src) && p.src[p.pos+1] == quote && p.src[p.pos+2] == quote {
		triple = true
		p.pos += 3
	} else {
		p.pos++
	}

	var sb strings.Builder
	for p.pos < len(p.src) {
		if triple {
			if p.pos+2 < len(p.src) && p.src[p.pos] == quote && p.src[p.pos+1] == quote && p.src[p.pos+2] == quote {
				p.pos += 3
				return sb.String(), nil
			}
		} else if p.src[p.pos] == quote {
			p.pos++
			return sb.String(), nil
		}

		ch := p.src[p.pos]
		if ch == '\\' && !raw && p.pos+1 < len(p.src) {
			p.pos++
			esc := p.src[p.pos]
			p.pos++
			switch esc {
			case 'n':
				sb.WriteByte('\n')
			case 't':
				sb.WriteByte('\t')
			case 'r':
				sb.WriteByte('\r')
			case '\\', '\'', '"':
				sb.WriteByte(esc)
			default:
				sb.WriteByte('\\')
				sb.WriteByte(esc)
			}
			continue
		}
		sb.WriteByte(ch)
		p.pos++
	}
	return "", fmt.Errorf("unterminated string literal")
}

func (p *pyParser) readNumber() (any, error) {
	start := p.pos
	if p.src[p.pos] == '-' {
		p.pos++
	}
	digits := 0
	isFloat := false
	for p.pos < len(p.src) {
		ch := p.src[p.pos]
		if ch >= '0' && ch <= '9' {
			digits++
			p.pos++
		} else if ch == '.' && !isFloat {
			isFloat = true
			p.pos++
		} else {
			break
		}
	}
	if digits == 0 {
		return nil, fmt.Errorf("invalid number literal")
	}
	raw := p.src[start:p.pos]
	if isFloat {
		return strconv.ParseFloat(raw, 64)
	}
	return strconv.Atoi(raw)
}

func (p *pyParser) parseSeq(open, close byte) ([]any, error) {
	if p.src[p.pos] != open {
		return nil, fmt.Errorf("expected %c", open)
	}
	p.pos++
	var items []any
	for {
		p.skipSpaceAndComments()
		if p.pos >= len(p.src) {
			return nil, fmt.Errorf("unterminated %c...%c", open, close)
		}
		if p.src[p.pos] == close {
			p.pos++
			return items, nil
		}
		v, err := p.parseExpr()
		if err != nil {
			return nil, err
		}
		items = append(items, v)
		p.skipSpaceAndComments()
		if p.pos < len(p.src) && p.src[p.pos] == ',' {
			p.pos++
			continue
		}
		if p.pos < len(p.src) && p.src[p.pos] == close {
			p.pos++
			return items, nil
		}
		return nil, fmt.Errorf("expected ',' or %c", close)
	}
}

func (p *pyParser) parseParenOrTuple() (any, error) {
	p.pos++ // skip '('
	p.skipSpaceAndComments()
	if p.pos < len(p.src) && p.src[p.pos] == ')' {
		p.pos++
		return []any{}, nil
	}
	first, err := p.parseExpr()
	if err != nil {
		return nil, err
	}
	p.skipSpaceAndComments()
	if p.pos < len(p.src) && p.src[p.pos] == ')' {
		p.pos++
		return first, nil
	}
	items := []any{first}
	for {
		p.skipSpaceAndComments()
		if p.pos >= len(p.src) {
			return nil, fmt.Errorf("unterminated tuple")
		}
		if p.src[p.pos] == ')' {
			p.pos++
			return items, nil
		}
		if p.src[p.pos] != ',' {
			return nil, fmt.Errorf("expected ',' or ')'")
		}
		p.pos++
		p.skipSpaceAndComments()
		if p.pos < len(p.src) && p.src[p.pos] == ')' {
			p.pos++
			return items, nil
		}
		v, err := p.parseExpr()
		if err != nil {
			return nil, err
		}
		items = append(items, v)
	}
}

func (p *pyParser) parseDict() (map[string]any, error) {
	p.pos++ // skip '{'
	m := make(map[string]any)
	for {
		p.skipSpaceAndComments()
		if p.pos >= len(p.src) {
			return nil, fmt.Errorf("unterminated dict")
		}
		if p.src[p.pos] == '}' {
			p.pos++
			return m, nil
		}
		kVal, err := p.parseExpr()
		if err != nil {
			return nil, err
		}
		keyStr := fmt.Sprint(kVal)
		p.skipSpaceAndComments()
		if p.pos >= len(p.src) || p.src[p.pos] != ':' {
			return nil, fmt.Errorf("expected ':' in dict")
		}
		p.pos++
		val, err := p.parseExpr()
		if err != nil {
			return nil, err
		}
		m[keyStr] = val
		p.skipSpaceAndComments()
		if p.pos < len(p.src) && p.src[p.pos] == ',' {
			p.pos++
			continue
		}
		if p.pos < len(p.src) && p.src[p.pos] == '}' {
			p.pos++
			return m, nil
		}
		return nil, fmt.Errorf("expected ',' or '}' in dict")
	}
}

func (p *pyParser) parseSafeCall(fnName string) (any, error) {
	args, err := p.parseSeq('(', ')')
	if err != nil {
		return nil, err
	}
	switch fnName {
	case "os.path.expanduser":
		if len(args) != 1 {
			return nil, fmt.Errorf("os.path.expanduser expects 1 arg")
		}
		s, ok := args[0].(string)
		if !ok {
			return nil, fmt.Errorf("os.path.expanduser expects string")
		}
		if strings.HasPrefix(s, "~/") {
			if home, err := os.UserHomeDir(); err == nil && home != "" {
				return filepath.Join(home, s[2:]), nil
			}
		}
		return s, nil
	case "os.path.join":
		parts := make([]string, 0, len(args))
		for _, a := range args {
			s, ok := a.(string)
			if !ok {
				return nil, fmt.Errorf("os.path.join expects string arguments")
			}
			parts = append(parts, s)
		}
		return filepath.Join(parts...), nil
	default:
		return nil, fmt.Errorf("non-static call %s() is never executed", fnName)
	}
}

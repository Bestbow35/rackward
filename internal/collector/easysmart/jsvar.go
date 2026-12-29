package easysmart

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// The pages carry their data as JavaScript in a script at the top:
//
//	var qvlan_ds = {
//	state:1,
//	vids:[
//	1,20
//	],
//	names:['Default','iot'],
//	tagMbrs:[0x0,0x31]
//	};

// jsVar reads the value of "var <name> = …" as encoding/json would give it:
// numbers (decimal or 0x…) as int64, strings, lists, objects.
func jsVar(page, name string) (any, error) {
	m := regexp.MustCompile(`\bvar\s+` + regexp.QuoteMeta(name) + `\s*=\s*`).FindStringIndex(page)
	if m == nil {
		return nil, fmt.Errorf("no %q in the page", name)
	}
	p := &jsParser{s: page[m[1]:]}
	v, err := p.value()
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	return v, nil
}

type jsParser struct {
	s     string
	i     int
	depth int
}

func (p *jsParser) peek() byte {
	for p.i < len(p.s) && strings.IndexByte(" \t\r\n", p.s[p.i]) >= 0 {
		p.i++
	}
	if p.i == len(p.s) {
		return 0
	}
	return p.s[p.i]
}

func (p *jsParser) word() string {
	p.peek()
	start := p.i
	for p.i < len(p.s) && (p.s[p.i] == '_' || p.s[p.i] == '-' || p.s[p.i] >= '0' && p.s[p.i] <= '9' || p.s[p.i]|0x20 >= 'a' && p.s[p.i]|0x20 <= 'z') {
		p.i++
	}
	return p.s[start:p.i]
}

func (p *jsParser) value() (any, error) {
	switch c := p.peek(); c {
	case '{':
		out := map[string]any{}
		err := p.list('}', func() error {
			k := p.word()
			if k == "" || p.peek() != ':' {
				return errors.New("a field without a name")
			}
			p.i++
			v, err := p.value()
			out[k] = v
			return err
		})
		return out, err
	case '[':
		out := []any{}
		err := p.list(']', func() error {
			v, err := p.value()
			out = append(out, v)
			return err
		})
		return out, err
	case '"', '\'':
		return p.str(c)
	}
	w := p.word()
	n, err := strconv.ParseInt(w, 0, 64)
	if err != nil {
		return nil, fmt.Errorf("%q isn't a value", w)
	}
	return n, nil
}

// maxDepth is far more than the pages use (2). Without a limit a hostile
// page overflows the stack, which ends the process: recover can't stop that.
const maxDepth = 16

// list reads items up to the closing bracket.
func (p *jsParser) list(end byte, item func() error) error {
	if p.depth++; p.depth > maxDepth {
		return errors.New("nested too deep")
	}
	defer func() { p.depth-- }()
	p.i++
	for {
		if p.peek() == end {
			p.i++
			return nil
		}
		if err := item(); err != nil {
			return err
		}
		switch p.peek() {
		case ',':
			p.i++
		case end:
		default:
			return errors.New("the list isn't closed")
		}
	}
}

// str reads a string. The switch doesn't escape what it prints, so a quote
// ends the string only when what follows can follow a string: a line end (as
// the firmware writes them), or a comma or bracket in a one-line list.
func (p *jsParser) str(q byte) (string, error) {
	p.i++
	start := p.i
	for ; p.i < len(p.s); p.i++ {
		if p.s[p.i] == '\n' {
			break
		}
		if p.s[p.i] != q {
			continue
		}
		rest := p.s[p.i+1:]
		if strings.HasPrefix(rest, "\n") || strings.HasPrefix(rest, "\r") || strings.HasPrefix(rest, ","+string(q)) || strings.HasPrefix(rest, ",\n") || strings.HasPrefix(rest, "]") && q == '\'' {
			v := p.s[start:p.i]
			p.i++
			return strings.ToValidUTF8(v, "?"), nil
		}
	}
	return "", errors.New("the text isn't closed")
}

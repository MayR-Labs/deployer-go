// Package dotenv reads and writes .env files: KEY=value lines, comments,
// optional `export `, and single-, double- or backtick-quoted values
// (double quotes understand \n \r \t \\ \" \$ escapes). Variables are not
// expanded.
package dotenv

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"
)

// Var is one variable
type Var struct {
	Key   string
	Value string
	// Missing writes the key commented out: its value couldn't be read
	Missing bool
	// Note is written as a comment after a missing key
	Note string
}

var keyRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_.\-]*$`)

// ValidKey reports whether k can be written as a dotenv key
func ValidKey(k string) bool { return keyRe.MatchString(k) }

// ReadFile parses a dotenv file
func ReadFile(path string) ([]Var, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	vars, err := Parse(data)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return vars, nil
}

// Parse reads dotenv content. Keys keep the order they first appear in; a
// repeated key takes the last value.
func Parse(data []byte) ([]Var, error) {
	s := strings.ReplaceAll(string(data), "\r\n", "\n")
	s = strings.TrimPrefix(s, "\ufeff")
	var out []Var
	index := map[string]int{}
	line := 1
	for len(s) > 0 {
		// one logical line (a quoted value may span several)
		start := line
		trimmed := strings.TrimLeft(s, " \t")
		if trimmed == "" || trimmed[0] == '\n' || trimmed[0] == '#' {
			s = skipLine(trimmed)
			line++
			continue
		}
		rest := trimmed
		if after, ok := strings.CutPrefix(rest, "export "); ok {
			rest = strings.TrimLeft(after, " \t")
		}
		eq := strings.IndexAny(rest, "=\n")
		if eq < 0 || rest[eq] != '=' {
			return nil, fmt.Errorf("line %d: expected KEY=value", start)
		}
		key := strings.TrimSpace(rest[:eq])
		if !ValidKey(key) {
			return nil, fmt.Errorf("line %d: invalid key %q", start, key)
		}
		rest = strings.TrimLeft(rest[eq+1:], " \t")
		value, remaining, lines, err := parseValue(rest)
		if err != nil {
			return nil, fmt.Errorf("line %d: %s: %w", start, key, err)
		}
		line += lines
		s = remaining
		if i, ok := index[key]; ok {
			out[i].Value = value
			continue
		}
		index[key] = len(out)
		out = append(out, Var{Key: key, Value: value})
	}
	return out, nil
}

// skipLine drops everything up to and including the next newline
func skipLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[i+1:]
	}
	return ""
}

// parseValue reads a value and returns it, what follows its line, and how
// many lines it used
func parseValue(s string) (value, rest string, lines int, err error) {
	if s == "" {
		return "", "", 1, nil
	}
	q := s[0]
	if q != '"' && q != '\'' && q != '`' {
		end := strings.IndexByte(s, '\n')
		raw := s
		rest = ""
		if end >= 0 {
			raw, rest = s[:end], s[end+1:]
		}
		// an unquoted value ends at " #"
		if i := strings.Index(raw, " #"); i >= 0 {
			raw = raw[:i]
		} else if i := strings.Index(raw, "\t#"); i >= 0 {
			raw = raw[:i]
		}
		return strings.TrimRight(raw, " \t"), rest, 1, nil
	}
	var b strings.Builder
	i := 1
	for ; i < len(s); i++ {
		c := s[i]
		if c == q {
			break
		}
		if c == '\\' && q == '"' && i+1 < len(s) {
			i++
			switch s[i] {
			case 'n':
				b.WriteByte('\n')
			case 'r':
				b.WriteByte('\r')
			case 't':
				b.WriteByte('\t')
			case '\\', '"', '$':
				b.WriteByte(s[i])
			default:
				b.WriteByte('\\')
				b.WriteByte(s[i])
			}
			continue
		}
		b.WriteByte(c)
	}
	if i >= len(s) {
		return "", "", 0, errors.New("unterminated quoted value")
	}
	value = b.String()
	lines = strings.Count(s[:i], "\n") + 1
	after := s[i+1:]
	tail, rest, _ := strings.Cut(after, "\n")
	tail = strings.TrimSpace(tail)
	if tail != "" && !strings.HasPrefix(tail, "#") {
		return "", "", 0, fmt.Errorf("unexpected %q after the closing quote", tail)
	}
	return value, rest, lines, nil
}

var bareRe = regexp.MustCompile(`^[A-Za-z0-9_./:@,+=\-]+$`)

// Quote formats a value for a dotenv file: bare when that is safe, in
// single quotes when it has no newline or single quote (so `$` isn't
// expanded by dotenv-expand), otherwise in double quotes with escapes
func Quote(v string) string {
	switch {
	case v == "":
		return ""
	case bareRe.MatchString(v):
		return v
	case !strings.ContainsAny(v, "'\n\r"):
		return "'" + v + "'"
	}
	r := strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`, "\r", `\r`, `$`, `\$`)
	return `"` + r.Replace(v) + `"`
}

// Format writes header lines as comments, then the variables in order
func Format(header []string, vars []Var) []byte {
	var b bytes.Buffer
	for _, h := range header {
		if h == "" {
			b.WriteString("#\n")
			continue
		}
		b.WriteString("# " + h + "\n")
	}
	if len(header) > 0 {
		b.WriteString("\n")
	}
	for _, v := range vars {
		if v.Missing {
			b.WriteString("# " + v.Key + "=")
			if v.Note != "" {
				b.WriteString("  # " + v.Note)
			}
			b.WriteString("\n")
			continue
		}
		b.WriteString(v.Key + "=" + Quote(v.Value) + "\n")
	}
	return b.Bytes()
}

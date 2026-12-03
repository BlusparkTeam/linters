package rules

import (
	"regexp"
	"strings"
)

var (
	// notCall matches the end of the code before a function name that is not a function call: a
	// method (`->`, `::`), a variable (`$dump(`), a namespaced function (`Foo\dump(`), a declaration
	// (`function dump(`), a class (`new Dump(`), an enum case (`case Die;`), a constant (`const EXIT`,
	// typed `const int EXIT`) or the end of an identifier PHP allows but `\b` does not see (non-ASCII
	// letters).
	notCall = regexp.MustCompile(`(?i)((->|::|\b(function\s*&?|new|case|const(\s[\w\\?|&()\s]*)?))\s*|\$|\w\\|[^\x00-\x7f])$`)
	// namedArgument matches the end of the code before the name of a named argument
	// (`foo(exit: true)`), which `:` (not `::`) follows.
	namedArgument = regexp.MustCompile(`[(,]$`)
	// dumperCall matches the end of the code before a static dump of Symfony's VarDumper, Tracy's
	// Debugger and Dumper, Kint or Doctrine's Debug.
	dumperCall = regexp.MustCompile(`(?i)\b(VarDumper|Debugger|Dumper|Kint|Debug)\s*::\s*$`)
	// heredocStart matches the start of a heredoc or nowdoc, its label (non-ASCII letters allowed)
	// in group 2.
	heredocStart = regexp.MustCompile(`^<<<[ \t]*(["']?)([A-Za-z_\x{80}-\x{10FFFF}][\w\x{80}-\x{10FFFF}]*)["']?\r?\n`)
)

// callsIn returns the calls in the PHP code of content (see phpCode): the matches of call that are
// function calls (see notCall), not the name of a named argument, with their line. Only the code
// just around a match, blanks trimmed (comments are blanked out), is looked at, so that long lines
// are scanned in linear time.
func callsIn(call *regexp.Regexp, content string) []phpCall {
	code := phpCode(content)
	var calls []phpCall
	line, counted := 1, 0
	for _, match := range call.FindAllStringIndex(code, -1) {
		before := strings.TrimRight(code[:match[0]], " \t\r\n")
		before = before[max(0, len(before)-64):]
		after := strings.TrimLeft(code[match[1]:], " \t\r\n")
		if namedArgument.MatchString(before) && strings.HasPrefix(after, ":") && !strings.HasPrefix(after, "::") {
			continue
		}
		if dumperCall.MatchString(before) || !notCall.MatchString(before) {
			line += strings.Count(code[counted:match[0]], "\n")
			counted = match[0]
			name := strings.TrimRight(code[match[0]:match[1]], " \t\r\n(")
			calls = append(calls, phpCall{name: name, line: line})
		}
	}
	return calls
}

// phpCall is a call callsIn found: the function name as written, and its line (from 1).
type phpCall struct {
	name string
	line int
}

// phpCode returns src with its inline HTML (outside `<?php … ?>`), comments, strings (heredocs
// included) and attributes (`#[…]`, up to the body of a closure in it) replaced by spaces, newlines
// kept, so that only PHP code is searched.
func phpCode(src string) string {
	code := []byte(src)
	blank := func(from, to int) {
		for k := from; k < to; k++ {
			if code[k] != '\n' {
				code[k] = ' '
			}
		}
	}
	at := func(i int, s string) bool { return strings.HasPrefix(src[i:], s) }
	i := 0
	html := func() {
		end := len(src)
		if j := strings.Index(src[i:], "<?"); j >= 0 {
			end = i + j
		}
		blank(i, end)
		i = min(end+2, len(src))
	}

	// attribute is the start of the attribute (`#[`) i is in, -1 outside; depth counts its open `[`.
	attribute, depth := -1, 0

	html()
	for i < len(src) {
		end := i + 1
		switch {
		case attribute < 0 && at(i, "#["):
			attribute, depth = i, 1
			i += 2
			continue
		case attribute >= 0 && src[i] == '{':
			// the body of a closure (PHP 8.5) is code: the attribute ends before it
			blank(attribute, i)
			attribute = -1
			i = end
			continue
		case attribute >= 0 && (src[i] == '[' || src[i] == ']'):
			if src[i] == '[' {
				depth++
			} else if depth--; depth == 0 {
				blank(attribute, i+1)
				attribute = -1
			}
			i = end
			continue
		case at(i, "?>"):
			i += 2
			html()
			continue
		case at(i, "/*"):
			end = len(src)
			if j := strings.Index(src[i+2:], "*/"); j >= 0 {
				end = i + 2 + j + 2
			}
		case at(i, "//") || at(i, "#") && !at(i, "#["):
			for end = i; end < len(src) && src[end] != '\n' && !at(end, "?>"); end++ {
			}
		case src[i] == '\'' || src[i] == '"' || src[i] == '`':
			for end = i + 1; end < len(src) && src[end] != src[i]; end++ {
				if src[end] == '\\' {
					end++
				}
			}
			end = min(end+1, len(src))
		case at(i, "<<<"):
			start := heredocStart.FindStringSubmatch(src[i:])
			if start == nil {
				end = i + 3
				break
			}
			end = len(src)
			closing := regexp.MustCompile(`(?m)^[ \t]*` + regexp.QuoteMeta(start[2]) + `([^\w\x{80}-\x{10FFFF}]|$)`)
			if loc := closing.FindStringIndex(src[i+len(start[0]):]); loc != nil {
				end = i + len(start[0]) + loc[1]
			}
		default:
			i = end
			continue
		}
		blank(i, end)
		i = end
	}
	return string(code)
}

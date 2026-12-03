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

// callsIn tells whether the PHP code of content (see phpCode) holds a match of call that is a
// function call (see notCall), not the name of a named argument. Only the code just around a match,
// blanks trimmed (comments are blanked out), is looked at, so that long lines are scanned in linear
// time.
func callsIn(call *regexp.Regexp, content string) bool {
	code := phpCode(content)
	for _, match := range call.FindAllStringIndex(code, -1) {
		before := strings.TrimRight(code[:match[0]], " \t\r\n")
		before = before[max(0, len(before)-64):]
		after := strings.TrimLeft(code[match[1]:], " \t\r\n")
		if namedArgument.MatchString(before) && strings.HasPrefix(after, ":") && !strings.HasPrefix(after, "::") {
			continue
		}
		if dumperCall.MatchString(before) || !notCall.MatchString(before) {
			return true
		}
	}
	return false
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

package rules

import (
	"regexp"
	"strings"
)

var (
	// notCall matches the end of the code before a function name that is not a function call: a
	// method (`->`, `::`), a variable (`$dump(`), a namespaced function (`Foo\dump(`), a declaration
	// (`function dump(`), a class (`new Dump(`), an enum case (`case Die;`) or the end of an
	// identifier PHP allows but `\b` does not see (non-ASCII letters).
	notCall = regexp.MustCompile(`(?i)((->|::|\b(function\s*&?|new|case))\s*|\$|\w\\|[^\x00-\x7f])$`)
	// dumperCall matches the end of the code before the static dump of Symfony's VarDumper and Tracy.
	dumperCall   = regexp.MustCompile(`(?i)\b(VarDumper|Debugger)::$`)
	heredocStart = regexp.MustCompile(`^<<<[ \t]*(["']?)(\w+)["']?\r?\n`)
)

// callsIn tells whether the PHP code of content (see phpCode) holds a match of call that is a
// function call (see notCall). Only the code just before a match is looked at, so that long lines
// are scanned in linear time.
func callsIn(call *regexp.Regexp, content string) bool {
	code := phpCode(content)
	for _, match := range call.FindAllStringIndex(code, -1) {
		before := code[max(0, match[0]-64):match[0]]
		if dumperCall.MatchString(before) || !notCall.MatchString(before) {
			return true
		}
	}
	return false
}

// phpCode returns src with its inline HTML (outside `<?php … ?>`), comments and strings (heredocs
// included) replaced by spaces, newlines kept, so that only PHP code is searched.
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

	html()
	for i < len(src) {
		end := i + 1
		switch {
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
			closing := regexp.MustCompile(`(?m)^[ \t]*` + start[2] + `\b`)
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

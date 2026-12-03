package rules

// ReportDir holds the reports the rules write, relative to the current directory; a rule creates it
// when it writes one. Every lint or fix run removes it, so it must hold nothing else: build/ itself
// may hold other tools' outputs.
const ReportDir = "build/linters"

func Rules() []Rule {
	return []Rule{
		// php
		&NoDump{},
		&NoSyntaxError{},
		&NoExit{},
		&Psr12{},
		&Psr1{},
		&Psr2{},
		&Symfony{},
		&PhpStan{},
		&PhpCS{},
		// javascript
		&EsLint{},
		&OxLint{},
		// agnostic
		&AstMetrics{},
	}
}

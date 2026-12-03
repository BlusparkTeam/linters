package engine

import (
	"errors"
	"fmt"
	"os"
	"sync"

	"github.com/Consoneo/linters/src/config"
	"github.com/Consoneo/linters/src/rules"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/lipgloss/table"
	"github.com/chelnak/ysmrr"
	log "github.com/sirupsen/logrus"
	"gopkg.in/yaml.v2"
)

type Analyse struct{}

type LintResult = rules.LintResult

// newSpinnerManager is replaced in tests.
var newSpinnerManager = func() ysmrr.SpinnerManager { return ysmrr.NewSpinnerManager() }

func (o *Analyse) Lint() error {
	return o.executeLint("lint")
}

func (o *Analyse) Fix() error {
	return o.executeLint("fix")
}

func (o *Analyse) executeLint(lintType string) error {
	lintFile := ".linters.yaml"

	// check if the file exists
	if _, err := os.Stat(lintFile); os.IsNotExist(err) {
		fmt.Println("File .linters.yaml does not exist")
		os.Exit(1)
	}

	// Load the .linters.yaml file
	file, err := os.Open(lintFile)
	if err != nil {
		fmt.Println("Error opening file: ", err)
		os.Exit(1)
	}
	defer file.Close()

	// Unmarshal the yaml file
	var linters map[string]interface{}
	decoder := yaml.NewDecoder(file)
	err = decoder.Decode(&linters)
	if err != nil {
		fmt.Println("Error decoding yaml: ", err)
		os.Exit(1)
	}

	wd, err := os.Getwd()
	if err != nil {
		fmt.Println("Error reading the current directory: ", err)
		os.Exit(1)
	}

	languages, err := parseLanguages(linters, wd)
	if err != nil {
		fmt.Println("Error in .linters.yaml: ", err)
		os.Exit(1)
	}

	// Ensure docker is installed
	_, err = rules.CheckIfDockerIsInstalled()
	if err != nil {
		fmt.Println("Docker is not installed")
		os.Exit(1)
	}

	// Empty the reports dir, and only it: build/ may hold other tools' outputs
	if err := os.RemoveAll(rules.ReportDir); err != nil {
		fmt.Println("Error removing "+rules.ReportDir+" directory: ", err)
		os.Exit(1)
	}

	if err := os.MkdirAll(rules.ReportDir, 0755); err != nil {
		log.Error("Error creating "+rules.ReportDir+" directory: ", err)
		os.Exit(1)
	}

	// Start spinner
	sm := newSpinnerManager()
	sm.Start()

	// Each job runs a rule on a src folder, or a custom command
	var jobs []func() []LintResult

	for _, lang := range languages {
		language := lang.name

		executionConfig := config.Config{
			Version: lang.version,
			Pattern: lang.pattern,
		}

		for _, dir := range lang.src {
			for _, rule := range lang.rules {
				for _, availableRule := range rules.Rules() {

					// if not applyable (same slug, pass)
					if availableRule.Slug() != rule {
						continue
					}

					// own copy: jobs of several src folders must not share Path
					executionConfig := executionConfig
					executionConfig.Path = dir

					jobs = append(jobs, func() []LintResult {
						spinner := sm.AddSpinner("(" + language + ") " + availableRule.Name())

						if lintType != "lint" && !availableRule.CanFix() {
							spinner.CompleteWithMessage("skipped: " + availableRule.Name())
							return []LintResult{}
						}

						results, err := runRule(availableRule, lintType, executionConfig)
						if err != nil {
							spinner.Error()
						} else {
							spinner.Complete()
						}

						return results
					})
				}
			}
		}

		// custom commands: once per language, they do not depend on src
		for _, command := range lang.commands {
			jobs = append(jobs, func() []LintResult {
				spinner := sm.AddSpinner("(" + language + ") " + command)

				customCommand := rules.CustomCommand{Command: command}
				_, err := customCommand.Execute()
				if err != nil {
					spinner.Error()
				} else {
					spinner.Complete()
				}

				var results []LintResult
				if err != nil {
					results = append(results, LintResult{
						Rule:     "custom-command",
						File:     command,
						Line:     0,
						Message:  err.Error(),
						Severity: "error",
					})
				}
				return results
			})
		}
	}

	// Lint jobs run in parallel. Fix jobs rewrite files, so they run one at a time: two fixers must
	// never rewrite the same file at once. Order: php, javascript, css, html; for each, every src
	// folder with the rules in their .linters.yaml order, then the custom commands.
	ch := make(chan []LintResult)
	go func() {
		if lintType == "lint" {
			var wg sync.WaitGroup
			for _, job := range jobs {
				wg.Add(1)
				go func() {
					defer wg.Done()
					ch <- job()
				}()
			}
			wg.Wait()
		} else {
			for _, job := range jobs {
				ch <- job()
			}
		}
		close(ch)
	}()

	// Collect all results
	allResults := []LintResult{}
	for results := range ch {
		allResults = append(allResults, results...)
	}

	// Stop the spinners before printing the summary (or exiting)
	sm.Stop()

	if len(allResults) > 0 {
		o.displaySummary(allResults, lintType)
		if lintType == "fix" {
			return errors.New("fix failed")
		}
		return errors.New("linting failed")
	}

	return nil
}

// runRule lints or fixes with a rule. A DetailedRule lint returns its own results; any other failure
// (simple lint or fix) is reported as a single error result.
func runRule(rule rules.Rule, lintType string, executionConfig config.Config) ([]LintResult, error) {
	var results []LintResult
	var err error

	if lintType == "lint" {
		// Use DetailedRule if available for rich output
		if detailedRule, ok := rule.(rules.DetailedRule); ok {
			return detailedRule.ExecuteDetailed(executionConfig)
		}
		// Fallback for simple rules
		_, err = rule.Execute(executionConfig)
	} else {
		_, err = rule.Fix(executionConfig)
	}

	if err != nil {
		results = append(results, LintResult{
			Rule:     rule.Slug(),
			File:     executionConfig.Path,
			Line:     0,
			Message:  err.Error(),
			Severity: "error",
		})
	}

	return results, err
}

func (o *Analyse) displaySummary(allResults []LintResult, lintType string) {
	title, count := "Linting Violations", "violation(s) found"
	if lintType == "fix" {
		title, count = "Fix Failures", "failure(s)"
	}

	style := lipgloss.NewStyle().
		Foreground(lipgloss.Color("196")).
		Bold(true).
		MarginTop(1)

	fmt.Println(style.Render("\n✗ " + title))

	// Group by file
	fileViolations := make(map[string][]LintResult)
	for _, r := range allResults {
		fileViolations[r.File] = append(fileViolations[r.File], r)
	}

	// Display per file
	for file, violations := range fileViolations {
		fileStyle := lipgloss.NewStyle().
			Foreground(lipgloss.Color("99")).
			Bold(true).
			MarginTop(1)

		fmt.Printf("\n%s (%d issues)\n", fileStyle.Render(file), len(violations))

		for _, v := range violations {
			icon := "⚠"
			color := "214"
			if v.Severity == "error" {
				icon = "✗"
				color = "196"
			}

			location := ""
			if v.Line > 0 {
				location = fmt.Sprintf(":%d", v.Line)
			}

			msgStyle := lipgloss.NewStyle().Foreground(lipgloss.Color(color))
			fmt.Println(msgStyle.Render(fmt.Sprintf("  %s Line%s [%s] %s", icon, location, v.Rule, v.Message)))
		}
	}

	// Summary line
	summaryStyle := lipgloss.NewStyle().
		Foreground(lipgloss.Color("196")).
		Bold(true).
		MarginTop(1)
	fmt.Println(summaryStyle.Render(fmt.Sprintf("\n✗ %d %s", len(allResults), count)))
}

func (o *Analyse) InitConfig() {
	// create a .linters.yaml file with basic configuration
	lintFile := ".linters.yaml"
	if _, err := os.Stat(lintFile); !os.IsNotExist(err) {
		fmt.Println(".linters.yaml already exists")
		os.Exit(1)
	}

	file, err := os.Create(lintFile)
	if err != nil {
		fmt.Println("Error creating file: ", err)
		os.Exit(1)
	}

	defer file.Close()

	template := `
lints:
  php:
    version: "8.4"
    src:
      - src
      - src2
    rules:
      - no-syntax-error
      - no-dump
      - no-exit
      - psr1
      - psr2
    commands:
      - bash mycustomcommand.sh

  javascript:
    version: "22"
    src:
      - ./front/
    rules:
      - eslint
`

	_, err = file.WriteString(template)
	if err != nil {
		fmt.Println("Error writing to file: ", err)
		os.Exit(1)
	}

	fmt.Println("File .linters.yaml created")
}

func (o *Analyse) Install(eventName string) {

	// Ensure current dir is a git repository
	if _, err := os.Stat(".git"); os.IsNotExist(err) {
		fmt.Println("Not a git repository")
		os.Exit(1)
	}

	// create a pre-commit hook
	hookFile := ".git/hooks/"+eventName
	if _, err := os.Stat(hookFile); !os.IsNotExist(err) {
		fmt.Println(eventName+" hook already exists")
		os.Exit(1)
	}

	file, err := os.Create(hookFile)
	if err != nil {
		fmt.Println("Error creating file: ", err)
		os.Exit(1)
	}

	defer file.Close()

	template := `#!/bin/sh
	linters lint
	`

	_, err = file.WriteString(template)
	if err != nil {
		fmt.Println("Error writing to file: ", err)
		os.Exit(1)
	}

	err = os.Chmod(hookFile, 0755)
	if err != nil {
		fmt.Println("Error changing permissions: ", err)
		os.Exit(1)
	}

	fmt.Println(eventName+" hook created")
}

func (o *Analyse) ListRules() {

	t := table.New().
		Border(lipgloss.NormalBorder()).
		BorderStyle(lipgloss.NewStyle().Foreground(lipgloss.Color("99"))).
		Headers("RULE", "DESCRIPTION", "AUTO FIX")

	availableRules := rules.Rules()
	yesText := lipgloss.NewStyle().Foreground(lipgloss.Color("118")).Render("yes")
	noText := lipgloss.NewStyle().Foreground(lipgloss.Color("196")).Render("no")
	for _, availableRule := range availableRules {
		fixable := noText
		if availableRule.CanFix() {
			fixable = yesText
		}
		t.Row(availableRule.Slug(), availableRule.Name(), fixable)
	}

	fmt.Println(t.Render())
}

func (o *Analyse) ListReports() {
	// List reports in the reports folder
	reports := []string{}
	folders, err := os.ReadDir(rules.ReportDir)
	if os.IsNotExist(err) {
		// A custom command may have recreated build/ during the run: no reports then
		return
	}
	if err != nil {
		fmt.Println("Error reading "+rules.ReportDir+" directory: ", err)
		os.Exit(1)
	}

	for _, folder := range folders {
		if folder.IsDir() {
			reports = append(reports, folder.Name())
		}
	}

	if len(reports) > 0 {

		style := lipgloss.NewStyle().Foreground(lipgloss.Color("99")).MarginTop(2)
		fmt.Fprintf(os.Stdout, "%s\n", style.Render("Some reports were generated"))

		t := table.New().
			Border(lipgloss.NormalBorder()).
			BorderStyle(lipgloss.NewStyle().Foreground(lipgloss.Color("99"))).
			Headers("REPORTS")

		for _, report := range reports {
			t.Row("./" + rules.ReportDir + "/" + report)
		}

		fmt.Println(t.Render())
	}
}

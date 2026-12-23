// Command retaincheck reads recorded LLM API requests and reports which fall
// outside the data-retention arrangement an organization has declared for
// each provider.
package main

import (
	"bufio"
	"bytes"
	_ "embed"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"maps"
	"net/url"
	"os"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/anuclei/retaincheck/internal/engine"
	"github.com/anuclei/retaincheck/internal/input"
	"github.com/anuclei/retaincheck/packs"
)

const usageHead = `retaincheck reads recorded LLM API requests and reports what each provider keeps
from them, for how long, and how to stop it.

Usage:
  retaincheck demo
  retaincheck scan FILE --standard
  retaincheck scan FILE --declare HOST=ARRANGEMENT [flags]
  retaincheck rules [--json] [--max-age DAYS]
  retaincheck help | version

demo scans a small built-in set of made-up requests, to show what a report
looks like.

scan reads recorded requests and reports what each provider keeps from them,
for how long, and how to stop it. rules prints every rule the tool holds, as
a table you can read without scanning anything.

FILE is a HAR file (as browser developer tools and proxies export), or holds
one recorded request per line as JSON:
  {"method": "POST", "url": "https://HOST/PATH", "headers": {...}, "body": {...}}
Use - to read standard input. The input is only ever read.

Scan flags:
  --standard                  you have each provider's standard terms, which is
                              what an organization has unless it has agreed
                              something else. Applies to every host without a
                              --declare of its own.
  --declare HOST=ARRANGEMENT  the arrangement you have for a host; repeatable.
                              It is never inferred. Requests to a host with no
                              declaration are unknown.
  --fact HOST:NAME=VALUE      something only you can know about a host, such as
                              an approved exception; repeatable
  --format auto|jsonl|har     how to read FILE (default auto: HAR when the name
                              ends in .har or the content starts like one,
                              otherwise one request per line)
  --url URL                   lines with no "url" are bodies that were POSTed
                              to URL. Without it such lines are unknown.
  --json                      print the full report as JSON
  --max-rule-age DAYS         warn when rules were last checked longer ago
                              than this (default 45)
  --max-line-bytes N          longest line to read (default 16777216); longer
                              lines are reported as unknown, not read

Verdicts, per request:
  ok       host, endpoint, model, tools, body fields and feature headers are
           all recognized, and nothing is kept beyond the declared arrangement
  outside  it uses something whose data is, or per the documentation may be,
           kept for longer than the arrangement says, or by someone else
  blocked  the provider should refuse it under the declared arrangement
  unknown  something is unrecognized, unreadable, or depends on a fact that
           was not supplied

Exit status: 0 every request is ok; 1 at least one is outside or blocked;
2 the scan could not run; 3 nothing was found but at least one request is
unknown, or no requests were read.

A clean result is not a compliance finding. The tool reports what providers
document. It cannot show what a provider really kept or deleted, read your
contract, or see unrecorded requests.

Covered hosts and what you can declare for them:
`

type multi []string

func (m *multi) String() string     { return strings.Join(*m, ",") }
func (m *multi) Set(v string) error { *m = append(*m, v); return nil }

// now is replaced in tests.
var now = time.Now

func main() { os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr)) }

// coverage lists every pack, from pack data. No provider is named in code.
func coverage(e *engine.Engine) string {
	var b strings.Builder
	for _, p := range e.Packs() {
		fmt.Fprintf(&b, "  %s  (%s; rules checked %s)\n", strings.Join(p.Hosts, ", "), p.Title, p.Checked)
		for _, name := range sortedKeys(p.Arrangements) {
			fmt.Fprintf(&b, "    --declare %s=%s\n        %s\n", p.Hosts[0], name, p.Arrangements[name])
		}
		for _, fact := range sortedKeys(p.Facts) {
			f := p.Facts[fact]
			fmt.Fprintf(&b, "    --fact %s:%s=%s\n        %s\n", p.Hosts[0], fact,
				strings.Join(sortedKeys(f.Values), "|"), f.About)
		}
	}
	return b.String()
}

func sortedKeys[V any](m map[string]V) []string {
	return slices.Sorted(maps.Keys(m))
}

func run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fail := func(format string, a ...any) int {
		fmt.Fprintln(stderr, "retaincheck:", clean(fmt.Sprintf(format, a...)))
		return engine.ExitError
	}
	loaded, err := packs.All()
	if err != nil {
		return fail("the built-in rule packs are invalid: %v", err)
	}
	eng, err := engine.New(loaded)
	if err != nil {
		return fail("the built-in rule packs are invalid: %v", err)
	}
	usage := func() { fmt.Fprint(stderr, usageHead, coverage(eng)) }
	// A mistyped flag gets a one-line pointer, not sixty lines of usage that
	// push the error off the screen.
	hint := func() { fmt.Fprintln(stderr, "retaincheck: run \"retaincheck help\" for usage") }
	if len(args) >= 1 {
		switch args[0] {
		case "help", "--help", "-h":
			fmt.Fprint(stdout, usageHead, coverage(eng))
			return engine.ExitOK
		case "version", "--version":
			fmt.Fprintln(stdout, "retaincheck", version())
			for _, p := range eng.Packs() {
				fmt.Fprintf(stdout, "  rules for %s checked %s\n", strings.Join(p.Hosts, ", "), p.Checked)
			}
			return engine.ExitOK
		}
	}
	if len(args) >= 1 && args[0] == "demo" {
		if len(args) > 1 {
			return fail("demo takes no arguments")
		}
		fmt.Fprintln(stdout, "These are made-up requests, built into the tool to show what a report looks like.")
		fmt.Fprintln(stdout, "Scan your own with: retaincheck scan FILE --standard")
		fmt.Fprintln(stdout)
		// A demo is a demonstration, not a check: it succeeds whatever it shows.
		if code := runScan(eng, bytes.NewReader(demoRequests), "built-in demo", "jsonl", input.Options{MaxLine: 1 << 20},
			standardFor(eng, engine.Declarations{Arrangement: map[string]string{}, Facts: map[string]map[string]string{}}), nil, false, stdout, fail); code == engine.ExitError {
			return code
		}
		return engine.ExitOK
	}
	if len(args) >= 1 && args[0] == "rules" {
		return runRules(eng, args[1:], stdout, stderr, hint, fail)
	}
	if len(args) < 1 || args[0] != "scan" {
		usage()
		return engine.ExitError
	}

	fs := flag.NewFlagSet("scan", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = hint
	var declares, facts multi
	var defaultURL string
	format := "auto"
	var asJSON, standard bool
	maxAge, maxLine := 45, 16<<20
	fs.Var(&declares, "declare", "")
	fs.Var(&facts, "fact", "")
	fs.StringVar(&defaultURL, "url", "", "")
	fs.StringVar(&format, "format", format, "")
	fs.BoolVar(&asJSON, "json", false, "")
	fs.BoolVar(&standard, "standard", false, "")
	fs.IntVar(&maxAge, "max-rule-age", maxAge, "")
	fs.IntVar(&maxLine, "max-line-bytes", maxLine, "")

	// The file and the flags may come in any order; Go's flag package stops
	// at the first non-flag argument, so keep parsing past it.
	file, rest := "", args[1:]
	for {
		if err := fs.Parse(rest); err != nil {
			return engine.ExitError
		}
		if fs.NArg() == 0 {
			break
		}
		if file != "" {
			return fail("unexpected argument %q (the input is already %q)", fs.Arg(0), file)
		}
		file = fs.Arg(0)
		rest = fs.Args()[1:]
	}
	if file == "" {
		return fail("scan needs an input file, or - for standard input")
	}
	if maxAge < 0 || maxAge > maxAgeDays || maxLine < 1 || maxLine > maxLineBytes {
		return fail("--max-rule-age must be between 0 and %d, and --max-line-bytes between 1 and %d", maxAgeDays, maxLineBytes)
	}

	decl, declWarnings, err := parseDeclarations(eng, declares, facts, standard)
	if err != nil {
		return fail("%v", err)
	}
	opt := input.Options{MaxLine: maxLine}
	if defaultURL != "" {
		u, err := url.Parse(defaultURL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
			return fail("--url must be an absolute http or https URL")
		}
		opt.DefaultURL = u
	}

	in := stdin
	what := "standard input"
	if file != "-" {
		// os.Open is read-only.
		f, err := os.Open(file)
		if err != nil {
			return fail("cannot open %q for reading", file)
		}
		defer f.Close()
		in, what = f, file
	}

	if format == "auto" {
		// A HAR file is one JSON document whose only top-level key is "log".
		// Recognize it by name or by how it starts, so that a capture saved
		// as .json is not misread as hundreds of broken lines.
		br := bufio.NewReaderSize(in, 64<<10)
		head, _ := br.Peek(512)
		in = br
		start := strings.Join(strings.Fields(strings.TrimPrefix(string(head), "\xef\xbb\xbf")), "")
		format = "jsonl"
		if strings.HasSuffix(strings.ToLower(file), ".har") || strings.HasPrefix(start, `{"log":`) {
			format = "har"
		}
	}
	return runScan(eng, in, what, format, opt, decl, append(declWarnings, eng.StaleWarnings(now(), time.Duration(maxAge)*24*time.Hour)...), asJSON, stdout, fail)
}

//go:embed testdata/synthetic.jsonl
var demoRequests []byte

// standardFor declares each pack's standard arrangement for every host that
// has no declaration of its own. It is something the user asks for; nothing
// about a request ever triggers it.
func standardFor(eng *engine.Engine, d engine.Declarations) engine.Declarations {
	for _, p := range eng.Packs() {
		for _, h := range p.Hosts {
			if _, declared := d.Arrangement[h]; !declared {
				d.Arrangement[h] = p.Standard
			}
		}
	}
	return d
}

// runScan reads the requests, judges them and prints the report.
func runScan(eng *engine.Engine, in io.Reader, what, format string, opt input.Options, decl engine.Declarations,
	warnings []string, asJSON bool, stdout io.Writer, fail func(string, ...any) int) int {
	rep := engine.NewReport()
	judge := func(rec engine.Record) { rep.Add(eng.Evaluate(rec, decl)) }
	switch format {
	case "jsonl":
		if err := input.Read(in, opt, judge); err != nil {
			return fail("%q could not be read to the end; stopped after %d lines", what, rep.Requests)
		}
	case "har":
		if opt.DefaultURL != nil {
			return fail("--url does not apply to a HAR file, which records each request's URL")
		}
		rep.Unit = "entry"
		if err := input.ReadHAR(in, maxHARBytes, judge); err != nil {
			return fail("%q: %v", what, err)
		}
	default:
		return fail("--format must be auto, jsonl or har")
	}
	rep.Finish(eng, decl)
	rep.Warnings = warnings

	if asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(rep); err != nil {
			return fail("could not write the report")
		}
	} else {
		rep.PrintText(stdout, clean(what), eng, decl)
	}
	return rep.ExitCode()
}

const (
	// maxHARBytes bounds a HAR file, which has to be read whole.
	maxHARBytes = 1 << 30
	// The largest values the size and age flags accept, so that arithmetic
	// on them cannot overflow.
	maxLineBytes = 1 << 30
	maxAgeDays   = 36500
)

// version reports the module version the binary was built from.
func version() string {
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" {
		return info.Main.Version
	}
	return "(devel)"
}

// runRules prints every rule the packs hold. With --max-age it also fails
// when any rule has gone unchecked for longer than that, which is how a
// scheduled job notices that the rules need another look.
func runRules(eng *engine.Engine, args []string, stdout, stderr io.Writer, hint func(), fail func(string, ...any) int) int {
	fs := flag.NewFlagSet("rules", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = hint
	asJSON := fs.Bool("json", false, "")
	maxAge := fs.Int("max-age", -1, "")
	if err := fs.Parse(args); err != nil {
		return engine.ExitError
	}
	if fs.NArg() > 0 {
		return fail("rules takes no arguments, only --json and --max-age")
	}
	if *maxAge > maxAgeDays {
		return fail("--max-age must be at most %d", maxAgeDays)
	}
	if *asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(eng.Packs()); err != nil {
			return fail("could not write the rules")
		}
	} else {
		printRules(stdout, eng)
	}
	if *maxAge >= 0 {
		if stale := eng.StaleWarnings(now(), time.Duration(*maxAge)*24*time.Hour); len(stale) > 0 {
			for _, s := range stale {
				fmt.Fprintln(stderr, "retaincheck:", s)
			}
			return engine.ExitFound
		}
	}
	return engine.ExitOK
}

func cell(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, "|", "\\|"), "\n", " ")
}

// printRules writes the rules as Markdown, grouped by pack and arrangement.
func printRules(w io.Writer, eng *engine.Engine) {
	fmt.Fprintln(w, "# What each provider keeps")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "This file is generated from the rule packs by `retaincheck rules`. Do not edit it by hand.")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "Every row is our reading of the provider's published documentation on the date shown,")
	fmt.Fprintln(w, "with a link to the page and the section it comes from. It is not a statement by the")
	fmt.Fprintln(w, "provider, and it cannot show what a provider really keeps or deletes. Your contract,")
	fmt.Fprintln(w, "if it says something different, is what applies to you.")
	for _, p := range eng.Packs() {
		fmt.Fprintf(w, "\n## %s\n\n", p.Title)
		fmt.Fprintf(w, "Host: `%s`. Rules last checked %s.\n", strings.Join(p.Hosts, "`, `"), p.Checked)
		if len(p.Always) > 0 {
			fmt.Fprintf(w, "\nWhatever the arrangement:\n\n")
			for _, c := range p.Always {
				fmt.Fprintf(w, "- %s ([%s](%s))\n", c.Text, c.Source.Section, c.Source.URL)
			}
		}
		for _, arr := range sortedKeys(p.Arrangements) {
			fmt.Fprintf(w, "\n### Declared as `%s`\n\n%s\n\n", arr, p.Arrangements[arr])
			fmt.Fprintln(w, "| Rule | Verdict | When it applies | What is kept | For how long | How to stop it | Source | Checked |")
			fmt.Fprintln(w, "|---|---|---|---|---|---|---|---|")
			for _, r := range p.Rules {
				if r.Arrangement != arr {
					continue
				}
				what, period, stop := "", "", ""
				if r.Kept != nil {
					what, period, stop = r.Kept.What, r.Kept.Period, r.Kept.Stop
					if r.Kept.Holder != "" {
						what += " (held by " + r.Kept.Holder + ")"
					}
				}
				fmt.Fprintf(w, "| `%s` | %s | %s | %s | %s | %s | [%s](%s) | %s |\n", r.ID, r.Verdict, cell(r.Reason),
					cell(what), cell(period), cell(stop), cell(r.Source.Section), r.Source.URL, r.Checked)
			}
		}
	}
}

// parseDeclarations reads --declare and --fact and checks them against the
// packs, so a misspelled arrangement stops the run instead of quietly making
// every request unknown.
func parseDeclarations(eng *engine.Engine, declares, facts []string, standard bool) (engine.Declarations, []string, error) {
	var warnings []string
	d := engine.Declarations{Arrangement: map[string]string{}, Facts: map[string]map[string]string{}}
	for _, s := range declares {
		host, arr, ok := strings.Cut(s, "=")
		host = strings.ToLower(strings.TrimSpace(host))
		if !ok || host == "" || arr == "" {
			return d, nil, fmt.Errorf("--declare %q is not in the form HOST=ARRANGEMENT", s)
		}
		ps := eng.PacksForHost(host)
		if len(ps) == 0 {
			return d, nil, fmt.Errorf("--declare %q: no rule pack covers that host, so nothing can be checked against it", s)
		}
		known := false
		for _, p := range ps {
			if _, has := p.Arrangements[arr]; has {
				known = true
			}
		}
		if !known {
			return d, nil, fmt.Errorf("--declare %q: that host's pack has no arrangement of that name; see retaincheck with no arguments", s)
		}
		if prev, dup := d.Arrangement[host]; dup && prev != arr {
			return d, nil, fmt.Errorf("--declare gives two arrangements for %s; scan each workspace or project separately", host)
		}
		d.Arrangement[host] = arr
	}
	if standard {
		d = standardFor(eng, d)
	}
	for _, s := range facts {
		left, value, ok := strings.Cut(s, "=")
		host, name, ok2 := strings.Cut(left, ":")
		host = strings.ToLower(strings.TrimSpace(host))
		if !ok || !ok2 || host == "" || name == "" || value == "" {
			return d, nil, fmt.Errorf("--fact %q is not in the form HOST:NAME=VALUE", s)
		}
		known := false
		for _, p := range eng.PacksForHost(host) {
			if f, has := p.Facts[name]; has {
				if _, hasV := f.Values[value]; hasV {
					known = true
				}
			}
		}
		if !known {
			return d, nil, fmt.Errorf("--fact %q: no pack for that host has that fact and value; see retaincheck with no arguments", s)
		}
		arr, declared := d.Arrangement[host]
		if !declared {
			return d, nil, fmt.Errorf("--fact %q: there is no --declare for that host, so the fact has nothing to apply to", s)
		}
		// A fact no rule looks at under the declared arrangement changes
		// nothing. Say so, in case the user expects it to.
		used := false
		for _, p := range eng.PacksForHost(host) {
			for _, r := range p.Rules {
				if _, has := r.When[name]; has && r.Arrangement == arr {
					used = true
				}
			}
		}
		if !used {
			warnings = append(warnings, fmt.Sprintf("the fact %s:%s has no effect under the arrangement %q; no rule for that arrangement depends on it", host, name, arr))
		}
		if d.Facts[host] == nil {
			d.Facts[host] = map[string]string{}
		}
		if prev, dup := d.Facts[host][name]; dup && prev != value {
			return d, nil, fmt.Errorf("--fact gives two values for %s:%s", host, name)
		}
		d.Facts[host][name] = value
	}
	return d, warnings, nil
}

// clean makes a value from the command line safe to print on a terminal.
func clean(s string) string {
	for _, r := range s {
		if !unicode.IsPrint(r) || r == utf8.RuneError {
			q := strconv.QuoteToASCII(s)
			return q[1 : len(q)-1]
		}
	}
	return s
}

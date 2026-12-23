package engine

import (
	"fmt"
	"io"
	"slices"
	"sort"
	"strconv"
	"strings"
)

// Report is the result of a whole scan.
type Report struct {
	// Requests is how many requests were read.
	Requests int            `json:"requests"`
	Counts   map[string]int `json:"requests_by_verdict"`
	// OKApartFromHeaders counts unknown requests whose only obstacle is
	// that headers were not recorded. They do not pass.
	OKApartFromHeaders int `json:"ok_apart_from_unrecorded_headers"`
	// Declared is the arrangement the user declared for each host.
	Declared map[string]string `json:"declared"`
	// Kept sums up what the judged requests leave behind, longest first.
	// Requests that are unknown or blocked are not counted in it.
	Kept []KeptRow `json:"kept"`
	// Always lists what each host's provider may keep whatever the request.
	Always   []AlwaysRow `json:"always,omitempty"`
	Warnings []string    `json:"warnings,omitempty"`
	Results  []Result    `json:"results"`
	// Unit names one request's position in the input: "line" or "entry".
	Unit string `json:"-"`
}

// KeptRow is one kind of retained data and how many requests cause it.
type KeptRow struct {
	Host     string `json:"host"`
	Requests int    `json:"requests"`
	Kept
	Rule    string `json:"rule"`
	Source  string `json:"source_url"`
	Section string `json:"source_section"`
	Checked string `json:"checked"`
	last    int
}

// AlwaysRow is a standing caveat about one host's provider.
type AlwaysRow struct {
	Host    string `json:"host"`
	Text    string `json:"text"`
	Source  string `json:"source_url"`
	Section string `json:"source_section"`
}

// NewReport returns an empty report.
func NewReport() *Report {
	return &Report{
		Counts:   map[string]int{VerdictOK: 0, VerdictOutside: 0, VerdictBlocked: 0, VerdictUnknown: 0},
		Declared: map[string]string{}, Kept: []KeptRow{}, Results: []Result{}, Unit: "line",
	}
}

// Add records one result.
func (r *Report) Add(res Result) {
	r.Requests++
	r.Counts[res.Verdict]++
	if res.OKApartFromHeaders {
		r.OKApartFromHeaders++
	}
	r.Results = append(r.Results, res)
	// Only a judged request is counted. A refused one leaves nothing behind,
	// and what an unknown one leaves behind is exactly what is not known.
	if res.Verdict != VerdictOK && res.Verdict != VerdictOutside {
		return
	}
	// When one rule says "not kept" and another says something is kept, the
	// second is the truth about this request; do not list it under both.
	longest := 0
	for _, f := range res.Findings {
		if f.Kept != nil && f.Kept.rank() > longest {
			longest = f.Kept.rank()
		}
	}
	for _, f := range res.Findings {
		if f.Kept == nil || (longest > 0 && f.Kept.rank() == 0) {
			continue
		}
		found := false
		for i := range r.Kept {
			row := &r.Kept[i]
			if row.Host == res.Host && row.Kept == *f.Kept {
				found = true
				if row.last != r.Requests {
					row.last = r.Requests
					row.Requests++
				}
			}
		}
		if !found {
			r.Kept = append(r.Kept, KeptRow{Host: res.Host, Requests: 1, Kept: *f.Kept, Rule: f.ID,
				Source: f.Source, Section: f.Section, Checked: f.Checked, last: r.Requests})
		}
	}
}

// Finish orders the summary and attaches what the user declared and each
// provider's standing caveats. Call it once, after the last Add.
func (r *Report) Finish(e *Engine, decl Declarations) {
	seen := map[string]bool{}
	for _, res := range r.Results {
		if res.Host == "" || seen[res.Host] {
			continue
		}
		seen[res.Host] = true
		if arr := decl.Arrangement[res.Host]; arr != "" {
			r.Declared[res.Host] = arr
		}
		for _, p := range e.PacksForHost(res.Host) {
			for _, c := range p.Always {
				r.Always = append(r.Always, AlwaysRow{Host: res.Host, Text: c.Text, Source: c.Source.URL, Section: c.Source.Section})
			}
		}
	}
	sort.SliceStable(r.Always, func(i, j int) bool { return r.Always[i].Host < r.Always[j].Host })
	sort.SliceStable(r.Kept, func(i, j int) bool {
		a, b := r.Kept[i], r.Kept[j]
		if a.Host != b.Host {
			return a.Host < b.Host
		}
		if a.rank() != b.rank() {
			return a.rank() > b.rank()
		}
		return a.Requests > b.Requests
	})
}

// Exit codes.
const (
	ExitOK      = 0 // every request is ok
	ExitFound   = 1 // at least one request is outside or blocked
	ExitError   = 2 // the scan could not run
	ExitUnknown = 3 // nothing found, but something could not be judged, or nothing was read
)

// ExitCode keeps "found something" apart from "cannot tell". Found wins
// when both are present; the report shows both counts.
func (r *Report) ExitCode() int {
	switch {
	case r.Counts[VerdictOutside]+r.Counts[VerdictBlocked] > 0:
		return ExitFound
	case r.Requests == 0 || r.Counts[VerdictUnknown] > 0:
		return ExitUnknown
	}
	return ExitOK
}

type group struct {
	host    string
	f       Finding
	wheres  []string
	lines   []int
	count   int
	firstAt int
	last    int
}

var verdictOrder = map[string]int{VerdictBlocked: 0, VerdictOutside: 1, VerdictUnknown: 2, VerdictNote: 3, VerdictOK: 4}

const (
	maxLinesShown  = 8
	maxWheresShown = 5
)

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return strconv.Itoa(n) + " " + many
}

// width is how wide the text report is allowed to be. Long sentences are
// wrapped to it; only a source URL may run past it.
const width = 100

// wrap breaks text into lines no wider than width, each starting with
// indent, and puts first in front of the first line in place of the indent.
func wrap(w io.Writer, first, indent, text string) {
	line := first
	for _, word := range strings.Fields(text) {
		if len(line)+1+len(word) > width && strings.TrimSpace(line) != "" && line != first {
			fmt.Fprintln(w, line)
			line = indent
		}
		if line == first || line == indent {
			line += word
		} else {
			line += " " + word
		}
	}
	fmt.Fprintln(w, line)
}

// sources numbers each distinct source once, so a row can cite "[2]" and the
// link is printed a single time at the end of the report.
type sources struct {
	order []string
	index map[string]int
}

func (s *sources) cite(url, section, checked string) string {
	if url == "" {
		return ""
	}
	key := section
	if checked != "" {
		key += ", checked " + checked
	}
	key += "\n      " + url
	if s.index == nil {
		s.index = map[string]int{}
	}
	n, ok := s.index[key]
	if !ok {
		s.order = append(s.order, key)
		n = len(s.order)
		s.index[key] = n
	}
	return " [" + strconv.Itoa(n) + "]"
}

// PrintText writes the human report. what names the input and comes from
// the command line, not from the input.
func (r *Report) PrintText(w io.Writer, what string, e *Engine, decl Declarations) {
	fmt.Fprintf(w, "%s: %s read\n", what, plural(r.Requests, "request", "requests"))
	found := r.Counts[VerdictOutside] + r.Counts[VerdictBlocked]
	switch {
	case r.Requests == 0:
		fmt.Fprintln(w, "RESULT: NOTHING TO CHECK — no requests were read, which is not the same as finding nothing")
	case found > 0:
		wrap(w, "RESULT: FOUND — ", "  ", plural(found, "request keeps", "requests keep")+
			" data beyond the arrangement you declared, or would be refused under it")
	case r.Counts[VerdictUnknown] > 0:
		fmt.Fprintf(w, "RESULT: CANNOT TELL — nothing was found, but %s could not be judged\n",
			plural(r.Counts[VerdictUnknown], "request", "requests"))
	default:
		wrap(w, "RESULT: ok — ", "  ", "every request read is recognized, and none keeps data beyond the arrangement you declared")
	}
	if r.Requests > 0 {
		fmt.Fprintf(w, "  ok %d, outside %d, blocked %d, unknown %d\n",
			r.Counts[VerdictOK], r.Counts[VerdictOutside], r.Counts[VerdictBlocked], r.Counts[VerdictUnknown])
	}
	if r.OKApartFromHeaders > 0 {
		fmt.Fprintf(w, "  %s would be ok if headers had been recorded; counted as unknown\n",
			plural(r.OKApartFromHeaders, "unknown request", "unknown requests"))
	}

	var src sources
	r.printKept(w, e, decl, &src)
	r.printFindings(w, e, decl, &src)
	if len(src.order) > 0 {
		fmt.Fprintln(w, "\nSOURCES")
		for i, s := range src.order {
			label, link, _ := strings.Cut(s, "\n")
			wrap(w, fmt.Sprintf("  [%d] ", i+1), "      ", label)
			fmt.Fprintln(w, link)
		}
	}

	for _, warn := range r.Warnings {
		fmt.Fprintln(w)
		wrap(w, "warning: ", "  ", warn)
	}
	if r.Requests > 0 {
		fmt.Fprintln(w, "\nThis reports what each provider's documentation says it keeps. It cannot show what a provider")
		fmt.Fprintln(w, "really kept or deleted, read your contract, or see requests that were not recorded.")
	}
}

// printKept is the answer to "is my data being retained?": what is kept,
// for how long, by whom, and how to stop it.
func (r *Report) printKept(w io.Writer, e *Engine, decl Declarations, src *sources) {
	if len(r.Kept) == 0 {
		return
	}
	fmt.Fprintln(w, "\nWHAT IS KEPT, according to each provider's documentation")
	lastHost := "\x00"
	for i, row := range r.Kept {
		if row.Host != lastHost {
			lastHost = row.Host
			fmt.Fprintf(w, "\n%s%s\n", row.Host, hostDetail(e, decl, row.Host))
		}
		what := row.What
		if row.Holder != "" {
			what += ", held by " + row.Holder
		}
		wrap(w, "  ", "      ", row.Period+": "+what+" ("+plural(row.Requests, "request", "requests")+")"+src.cite(row.Source, row.Section, row.Checked))
		if row.Stop != "" {
			wrap(w, "      to stop: ", "      ", row.Stop)
		}
		if i == len(r.Kept)-1 || r.Kept[i+1].Host != row.Host {
			for _, a := range r.Always {
				if a.Host == row.Host {
					wrap(w, "  always: ", "      ", a.Text+src.cite(a.Source, a.Section, ""))
				}
			}
		}
	}
	if n := r.Counts[VerdictUnknown] + r.Counts[VerdictBlocked]; n > 0 {
		verb := "are"
		if n == 1 {
			verb = "is"
		}
		fmt.Fprintf(w, "\n  %s that could not be judged or would be refused %s not counted above.\n", plural(n, "request", "requests"), verb)
	}
}

func (r *Report) printFindings(w io.Writer, e *Engine, decl Declarations, src *sources) {
	groups := map[string]*group{}
	var order []*group
	for _, res := range r.Results {
		for _, f := range res.Findings {
			if f.Verdict == VerdictOK {
				continue
			}
			// A rule can end in different verdicts for different requests,
			// so the verdict is part of what makes a group.
			k := res.Host + "\x00" + f.ID + "\x00" + f.Verdict
			g := groups[k]
			if g == nil {
				g = &group{host: res.Host, f: f, firstAt: res.Line}
				groups[k] = g
				order = append(order, g)
			}
			if f.Where != "" && len(g.wheres) < maxWheresShown && !slices.Contains(g.wheres, f.Where) {
				g.wheres = append(g.wheres, f.Where)
			}
			if g.last != res.Line {
				g.last = res.Line
				g.count++
				if len(g.lines) < maxLinesShown {
					g.lines = append(g.lines, res.Line)
				}
			}
		}
	}
	if len(order) == 0 {
		return
	}
	sort.SliceStable(order, func(i, j int) bool {
		a, b := order[i], order[j]
		if a.host != b.host {
			// Requests with no recognized host come last.
			if a.host == "" || b.host == "" {
				return b.host == ""
			}
			return a.host < b.host
		}
		if verdictOrder[a.f.Verdict] != verdictOrder[b.f.Verdict] {
			return verdictOrder[a.f.Verdict] < verdictOrder[b.f.Verdict]
		}
		return a.firstAt < b.firstAt
	})
	fmt.Fprintln(w, "\nFINDINGS")
	lastHost := "\x00"
	for _, g := range order {
		if g.host != lastHost {
			lastHost = g.host
			if g.host == "" {
				fmt.Fprintln(w, "\nrequests with no recognized host")
			} else {
				fmt.Fprintf(w, "\n%s%s\n", g.host, hostDetail(e, decl, g.host))
			}
		}
		nums := make([]string, len(g.lines))
		for i, n := range g.lines {
			nums[i] = strconv.Itoa(n)
		}
		more := ""
		if g.count > len(g.lines) {
			more = fmt.Sprintf(" and %d more", g.count-len(g.lines))
		}
		fmt.Fprintf(w, "  %-7s %s — %s, %s %s%s%s\n", strings.ToUpper(g.f.Verdict), g.f.ID,
			plural(g.count, "request", "requests"), r.Unit, strings.Join(nums, ", "), more, src.cite(g.f.Source, g.f.Section, g.f.Checked))
		wrap(w, "          ", "          ", g.f.Reason)
		if len(g.wheres) > 0 {
			more := ""
			if len(g.wheres) == maxWheresShown {
				more = "; --json lists more"
			}
			wrap(w, "          where: ", "          ", strings.Join(g.wheres, "; ")+more)
		}
		if g.f.Action != "" {
			wrap(w, "          provider: ", "          ", g.f.Action)
		}
	}
}

func hostDetail(e *Engine, decl Declarations, host string) string {
	var ids []string
	for _, p := range e.PacksForHost(host) {
		ids = append(ids, p.ID+", checked "+p.Checked)
	}
	arr := decl.Arrangement[host]
	if arr == "" {
		arr = "nothing"
	}
	return fmt.Sprintf(" (pack %s; declared %s)", strings.Join(ids, "; pack "), arr)
}

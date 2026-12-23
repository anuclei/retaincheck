// Package engine judges recorded API requests against rule packs.
//
// It knows nothing about any provider. Hosts, endpoints, models, tools,
// arrangement names and every rule come from pack data. The engine supplies
// only the mechanics: choosing a pack by host and path, checking that
// everything in a request is something the pack can judge, evaluating rules,
// and turning the findings into a verdict.
//
// No string from a scanned request ever reaches a Result. Every name a Result
// carries is copied from the pack, and every location is a position (a line
// number, an index), so a report cannot leak what the input contained.
package engine

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/anuclei/retaincheck/internal/jsonx"
)

// Verdicts a rule can give.
const (
	VerdictOK      = "ok"
	VerdictOutside = "outside"
	VerdictBlocked = "blocked"
	VerdictUnknown = "unknown"
	// VerdictNote is information that does not change a request's verdict,
	// such as a setting the provider silently overrides.
	VerdictNote = "note"
)

// What the provider does with a matching request.
const (
	ActionNone    = "none"    // nothing beyond normal handling
	ActionRefuses = "refuses" // rejects the request
	ActionAlters  = "alters"  // accepts it but silently changes a setting
	ActionRetains = "retains" // accepts it and keeps data
	// ActionMayRetain is for documentation that says data "may" be kept and
	// does not say the request is refused: the outcome is implied, not stated.
	ActionMayRetain = "may-retain"
	ActionUnstated  = "unstated" // the provider's documentation does not say
)

var actionText = map[string]string{
	ActionNone:      "",
	ActionRefuses:   "refuses the request",
	ActionAlters:    "accepts the request but silently changes it",
	ActionRetains:   "accepts the request and keeps data",
	ActionMayRetain: "may keep data, per the documentation, which does not say the request is refused",
	ActionUnstated:  "not stated in the provider's documentation",
}

// DateLayout is how packs write dates.
const DateLayout = "2006-01-02"

// Pack is the rules for one API on one or more hosts.
type Pack struct {
	ID    string   `json:"id"`
	Title string   `json:"title"`
	API   string   `json:"api"`
	Hosts []string `json:"hosts"`
	// PathPrefix narrows the pack to part of a host, for hosts that serve
	// several APIs under different terms. Empty means the whole host.
	PathPrefix string `json:"path_prefix,omitempty"`
	// Checked is the date the pack was last compared with its sources.
	Checked string `json:"checked"`
	// Arrangements are the names a user may declare, with what each means
	// at this provider.
	Arrangements map[string]string `json:"arrangements"`
	// Standard names the arrangement an organization has unless it has
	// agreed something else with the provider.
	Standard string `json:"standard"`
	// Facts are further things only the user can know.
	Facts map[string]Fact `json:"facts,omitempty"`
	// Headers are request headers whose tokens must all be known.
	Headers []HeaderSpec `json:"headers,omitempty"`
	// Signal names a response header in which the provider itself reports
	// which arrangement applied to the request. Nil when it has none.
	Signal *Signal `json:"arrangement_header,omitempty"`
	// Always lists what the provider may keep whatever the arrangement and
	// whatever the request, such as content its safety systems flag.
	Always []Caveat `json:"always,omitempty"`
	// Vocab holds the named lists of identifiers the pack can judge.
	Vocab     map[string][]string `json:"vocab,omitempty"`
	Endpoints []Endpoint          `json:"endpoints"`
	Rules     []Rule              `json:"rules"`
}

// Caveat is a standing statement about a provider, with its source.
type Caveat struct {
	Text   string `json:"text"`
	Source Source `json:"source"`
}

// Kept says what a provider keeps when a rule matches, and for how long.
type Kept struct {
	// What is kept, in a few words: "prompts and outputs", "uploaded files".
	What string `json:"what"`
	// Period is the time limit as the documentation gives it.
	Period string `json:"period"`
	// Days is the upper bound in days, or 0 when nothing is kept.
	Days int `json:"days"`
	// OpenEnded marks data kept until someone deletes it, or with no
	// stated limit. It sorts above any number of days.
	OpenEnded bool `json:"open_ended,omitempty"`
	// Holder is who keeps it when that is not the provider itself.
	Holder string `json:"holder,omitempty"`
	// Stop says how to shorten or avoid the retention, when there is a way.
	Stop string `json:"stop,omitempty"`
}

// rank orders retention from longest to shortest.
func (k *Kept) rank() int {
	if k.OpenEnded {
		return 1 << 30
	}
	return k.Days
}

// Fact is something the user declares because no request shows it.
type Fact struct {
	About  string            `json:"about"`
	Values map[string]string `json:"values"`
}

// Signal is a response header that reports the arrangement.
type Signal struct {
	Name string `json:"name"`
	// Values maps a header value, lower case, to one of the pack's
	// arrangements.
	Values map[string]string `json:"values"`
	Source Source            `json:"source"`
}

// UnlistedAccepted is the Endpoint.UnlistedFields setting for a provider
// that accepts body fields its reference does not list.
const UnlistedAccepted = "accepted"

// HeaderSpec names a header that lists feature tokens.
type HeaderSpec struct {
	Name  string `json:"name"`
	Split string `json:"split"`
	Vocab string `json:"vocab"`
}

// Endpoint is one method-and-path the pack recognizes.
type Endpoint struct {
	ID string `json:"id"`
	// Methods lists HTTP methods, or "*" for any.
	Methods []string `json:"methods"`
	// Path is a pattern: literal segments, "{name}" for exactly one
	// segment, and a final "**" for the path itself and anything under it.
	Path string `json:"path"`
	// Body is "json" when the body must be inspected, "opaque" when the
	// endpoint alone decides.
	Body string `json:"body"`
	// Fields are the top-level body keys the pack can judge.
	Fields []string `json:"fields,omitempty"`
	// UnlistedFields says what a body key outside Fields means. Empty, the
	// default, makes the request unknown: the provider refuses fields it
	// does not document, so one that is served is a feature the pack has
	// not caught up with. "accepted" is for a provider seen to accept any
	// field name: there an unlisted key says nothing, and is only noted.
	UnlistedFields string `json:"unlisted_fields,omitempty"`
	// Model says where the model name is and which list it must be in.
	// Nil means the model is not a criterion at this endpoint.
	Model  *ModelSpec  `json:"model,omitempty"`
	Values []ValueSpec `json:"values,omitempty"`
}

// ModelSpec locates the model in a JSON body.
type ModelSpec struct {
	Path  string `json:"path"`
	Vocab string `json:"vocab"`
	// Trim ignores white space around the name, for a provider whose
	// schema allows it.
	Trim bool `json:"trim,omitempty"`
}

// ValueSpec requires one key of every element of an array to be in a list.
type ValueSpec struct {
	Array string `json:"array"`
	Key   string `json:"key"`
	Vocab string `json:"vocab"`
	// MissingOK accepts elements without the key.
	MissingOK bool `json:"missing_ok,omitempty"`
}

// Source says where a rule comes from.
type Source struct {
	URL     string `json:"url"`
	Section string `json:"section"`
}

// Rule is one statement about what a provider does.
type Rule struct {
	ID          string `json:"id"`
	Arrangement string `json:"arrangement"`
	// Endpoints lists endpoint ids; empty means every endpoint in the pack.
	Endpoints []string `json:"endpoints,omitempty"`
	// Methods limits the rule to these HTTP methods; empty means any. It
	// separates a request that sends content from one that only reads or
	// deletes what is already stored.
	Methods []string `json:"methods,omitempty"`
	// When restricts the rule by declared facts: every listed fact must
	// have one of the listed values. "" stands for "not declared".
	When map[string][]string `json:"when,omitempty"`
	// Match is a condition on the body; nil always matches.
	Match   *Pred  `json:"match,omitempty"`
	Verdict string `json:"verdict"`
	Action  string `json:"action"`
	Reason  string `json:"reason"`
	// Kept is required on "ok" and "outside" rules: a verdict about
	// retention must say what is retained.
	Kept   *Kept  `json:"kept,omitempty"`
	Source Source `json:"source"`
	// Checked overrides the pack's date for this rule.
	Checked string `json:"checked,omitempty"`
}

// Pred is a condition on a JSON value. Exactly one field is set.
type Pred struct {
	All       []*Pred    `json:"all,omitempty"`
	Any       []*Pred    `json:"any,omitempty"`
	Not       *Pred      `json:"not,omitempty"`
	Exists    string     `json:"exists,omitempty"`   // present and not null
	NonEmpty  string     `json:"nonempty,omitempty"` // a non-empty array, object or string
	Eq        *EqPred    `json:"eq,omitempty"`
	In        *InPred    `json:"in,omitempty"`
	Elem      *ElemPred  `json:"elem,omitempty"`
	VersionGE *VersionGE `json:"version_ge,omitempty"`
}

// EqPred matches when the value at Path equals Value.
type EqPred struct {
	Path  string          `json:"path"`
	Value json.RawMessage `json:"value"`
	v     *jsonx.Value
}

// InPred matches when the value at Path equals one of Values.
type InPred struct {
	Path   string            `json:"path"`
	Values []json.RawMessage `json:"values"`
	vs     []*jsonx.Value
}

// ElemPred matches when some element of the array at Path satisfies Where.
type ElemPred struct {
	Path  string `json:"path"`
	Where *Pred  `json:"where"`
}

// VersionGE matches a string made of Prefix and an eight-digit date that is
// Min or later. It expresses a documented range such as "this version and
// later" without matching anything that merely starts the same way.
type VersionGE struct {
	Path   string `json:"path"`
	Prefix string `json:"prefix"`
	Min    int    `json:"min"`
}

// LoadPack decodes and validates one pack. Unknown keys are errors, so a
// misspelled field cannot silently disable a rule.
func LoadPack(data []byte) (*Pack, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var p Pack
	if err := dec.Decode(&p); err != nil {
		return nil, fmt.Errorf("pack: %w", err)
	}
	if err := p.validate(); err != nil {
		return nil, fmt.Errorf("pack %q: %w", p.ID, err)
	}
	return &p, nil
}

func (p *Pack) validate() error {
	if p.ID == "" || p.Title == "" || p.API == "" || len(p.Hosts) == 0 {
		return fmt.Errorf("id, title, api and hosts are required")
	}
	for _, h := range p.Hosts {
		if h != strings.ToLower(h) || strings.ContainsAny(h, "/:* ") {
			return fmt.Errorf("host %q must be a lower-case host name", h)
		}
	}
	if _, err := time.Parse(DateLayout, p.Checked); err != nil {
		return fmt.Errorf("checked date %q is not YYYY-MM-DD", p.Checked)
	}
	if len(p.Arrangements) == 0 {
		return fmt.Errorf("no arrangements")
	}
	if _, ok := p.Arrangements[p.Standard]; !ok {
		return fmt.Errorf("standard must name one of the pack's arrangements")
	}
	for _, h := range p.Headers {
		if h.Name != strings.ToLower(h.Name) || h.Name == "" || h.Split == "" {
			return fmt.Errorf("header spec needs a lower-case name and a separator")
		}
		if _, ok := p.Vocab[h.Vocab]; !ok {
			return fmt.Errorf("header %q names unknown list %q", h.Name, h.Vocab)
		}
	}
	if s := p.Signal; s != nil {
		if s.Name == "" || s.Name != strings.ToLower(s.Name) || len(s.Values) == 0 || s.Source.URL == "" || s.Source.Section == "" {
			return fmt.Errorf("arrangement_header needs a lower-case name, values and a source")
		}
		for v, arr := range s.Values {
			if _, ok := p.Arrangements[arr]; !ok || v != strings.ToLower(strings.TrimSpace(v)) {
				return fmt.Errorf("arrangement_header value %q must be lower case and name one of the pack's arrangements", v)
			}
		}
	}
	for _, c := range p.Always {
		if c.Text == "" || c.Source.URL == "" || c.Source.Section == "" {
			return fmt.Errorf("an always entry needs text and a source")
		}
	}
	eps := map[string]bool{}
	for _, e := range p.Endpoints {
		if e.ID == "" || eps[e.ID] {
			return fmt.Errorf("endpoint id %q is empty or repeated", e.ID)
		}
		eps[e.ID] = true
		if len(e.Methods) == 0 || !strings.HasPrefix(e.Path, "/") {
			return fmt.Errorf("endpoint %q needs methods and an absolute path", e.ID)
		}
		if e.Body != "json" && e.Body != "opaque" {
			return fmt.Errorf("endpoint %q: body must be json or opaque", e.ID)
		}
		if e.Body == "opaque" && (len(e.Fields) > 0 || e.Model != nil || len(e.Values) > 0 || e.UnlistedFields != "") {
			return fmt.Errorf("endpoint %q: an opaque body cannot have fields, model or values", e.ID)
		}
		if e.UnlistedFields != "" && e.UnlistedFields != UnlistedAccepted {
			return fmt.Errorf("endpoint %q: unlisted_fields must be empty or %q", e.ID, UnlistedAccepted)
		}
		if e.Model != nil {
			if _, ok := p.Vocab[e.Model.Vocab]; !ok {
				return fmt.Errorf("endpoint %q names unknown list %q", e.ID, e.Model.Vocab)
			}
		}
		for _, v := range e.Values {
			if _, ok := p.Vocab[v.Vocab]; !ok {
				return fmt.Errorf("endpoint %q names unknown list %q", e.ID, v.Vocab)
			}
		}
	}
	ids := map[string]bool{}
	for i := range p.Rules {
		r := &p.Rules[i]
		if r.ID == "" || ids[r.ID] {
			return fmt.Errorf("rule id %q is empty or repeated", r.ID)
		}
		ids[r.ID] = true
		if _, ok := p.Arrangements[r.Arrangement]; !ok {
			return fmt.Errorf("rule %s: unknown arrangement %q", r.ID, r.Arrangement)
		}
		switch r.Verdict {
		case VerdictOK, VerdictOutside, VerdictBlocked, VerdictUnknown, VerdictNote:
		default:
			return fmt.Errorf("rule %s: unknown verdict %q", r.ID, r.Verdict)
		}
		if _, ok := actionText[r.Action]; !ok {
			return fmt.Errorf("rule %s: unknown action %q", r.ID, r.Action)
		}
		if r.Reason == "" || r.Source.URL == "" || r.Source.Section == "" {
			return fmt.Errorf("rule %s: reason, source url and source section are required", r.ID)
		}
		if (r.Verdict == VerdictOK || r.Verdict == VerdictOutside) && r.Kept == nil {
			return fmt.Errorf("rule %s: an ok or outside rule must say what is kept", r.ID)
		}
		if k := r.Kept; k != nil {
			if k.What == "" || k.Period == "" || k.Days < 0 || (k.OpenEnded && k.Days != 0) {
				return fmt.Errorf("rule %s: kept needs what and period, and days only when it is not open-ended", r.ID)
			}
		}
		if r.Checked == "" {
			r.Checked = p.Checked
		}
		if _, err := time.Parse(DateLayout, r.Checked); err != nil {
			return fmt.Errorf("rule %s: checked date is not YYYY-MM-DD", r.ID)
		}
		for _, m := range r.Methods {
			if m == "" || m != strings.ToUpper(m) {
				return fmt.Errorf("rule %s: method %q must be upper case", r.ID, m)
			}
		}
		for _, e := range r.Endpoints {
			if !eps[e] {
				return fmt.Errorf("rule %s: unknown endpoint %q", r.ID, e)
			}
		}
		for fact, vals := range r.When {
			f, ok := p.Facts[fact]
			if !ok {
				return fmt.Errorf("rule %s: unknown fact %q", r.ID, fact)
			}
			for _, v := range vals {
				if _, ok := f.Values[v]; !ok && v != "" {
					return fmt.Errorf("rule %s: fact %q has no value %q", r.ID, fact, v)
				}
			}
		}
		if r.Match != nil {
			if err := r.Match.compile(); err != nil {
				return fmt.Errorf("rule %s: %w", r.ID, err)
			}
		}
	}
	return nil
}

func parseRaw(raw json.RawMessage) (*jsonx.Value, error) {
	v, _, err := jsonx.Parse(raw)
	return v, err
}

// compile checks that exactly one condition is set and prepares its values.
func (p *Pred) compile() error {
	n := 0
	if p.All != nil {
		n++
	}
	if p.Any != nil {
		n++
	}
	if p.Not != nil {
		n++
	}
	if p.Exists != "" {
		n++
	}
	if p.NonEmpty != "" {
		n++
	}
	if p.Eq != nil {
		n++
	}
	if p.In != nil {
		n++
	}
	if p.Elem != nil {
		n++
	}
	if p.VersionGE != nil {
		n++
	}
	if n != 1 {
		return fmt.Errorf("a condition must set exactly one of all, any, not, exists, nonempty, eq, in, elem, version_ge")
	}
	for _, c := range append(append([]*Pred{}, p.All...), p.Any...) {
		if c == nil {
			return fmt.Errorf("empty condition in a list")
		}
		if err := c.compile(); err != nil {
			return err
		}
	}
	if p.Not != nil {
		return p.Not.compile()
	}
	if p.Eq != nil {
		v, err := parseRaw(p.Eq.Value)
		if err != nil {
			return fmt.Errorf("eq value is not JSON")
		}
		p.Eq.v = v
	}
	if p.In != nil {
		if len(p.In.Values) == 0 {
			return fmt.Errorf("in needs values")
		}
		for _, raw := range p.In.Values {
			v, err := parseRaw(raw)
			if err != nil {
				return fmt.Errorf("in value is not JSON")
			}
			p.In.vs = append(p.In.vs, v)
		}
	}
	if p.Elem != nil {
		if p.Elem.Where == nil {
			return fmt.Errorf("elem needs where")
		}
		return p.Elem.Where.compile()
	}
	if p.VersionGE != nil && (p.VersionGE.Prefix == "" || p.VersionGE.Min < 10000000 || p.VersionGE.Min > 99999999) {
		return fmt.Errorf("version_ge needs a prefix and an eight-digit minimum")
	}
	return nil
}

// eval reports whether the condition holds for v. A nil v satisfies nothing
// except through not.
func (p *Pred) eval(v *jsonx.Value) bool {
	switch {
	case p.All != nil:
		for _, c := range p.All {
			if !c.eval(v) {
				return false
			}
		}
		return true
	case p.Any != nil:
		for _, c := range p.Any {
			if c.eval(v) {
				return true
			}
		}
		return false
	case p.Not != nil:
		return !p.Not.eval(v)
	case p.Exists != "":
		got, ok := v.Lookup(p.Exists)
		return ok && got.Kind != jsonx.Null
	case p.NonEmpty != "":
		got, ok := v.Lookup(p.NonEmpty)
		if !ok {
			return false
		}
		switch got.Kind {
		case jsonx.Array:
			return len(got.Arr) > 0
		case jsonx.Object:
			return len(got.Obj) > 0
		case jsonx.String:
			return got.S != ""
		}
		return false
	case p.Eq != nil:
		got, ok := v.Lookup(p.Eq.Path)
		return ok && jsonx.Equal(got, p.Eq.v)
	case p.In != nil:
		got, ok := v.Lookup(p.In.Path)
		if !ok {
			return false
		}
		for _, want := range p.In.vs {
			if jsonx.Equal(got, want) {
				return true
			}
		}
		return false
	case p.Elem != nil:
		got, ok := v.Lookup(p.Elem.Path)
		if !ok || got.Kind != jsonx.Array {
			return false
		}
		for _, el := range got.Arr {
			if p.Elem.Where.eval(el) {
				return true
			}
		}
		return false
	case p.VersionGE != nil:
		got, ok := v.Lookup(p.VersionGE.Path)
		if !ok || got.Kind != jsonx.String || !strings.HasPrefix(got.S, p.VersionGE.Prefix) {
			return false
		}
		rest := got.S[len(p.VersionGE.Prefix):]
		if len(rest) != 8 {
			return false
		}
		n := 0
		for _, c := range rest {
			if c < '0' || c > '9' {
				return false
			}
			n = n*10 + int(c-'0')
		}
		return n >= p.VersionGE.Min
	}
	return false
}

// matchPath reports whether path fits pattern (see Endpoint.Path).
func matchPath(pattern, path string) bool {
	if len(path) > 1 {
		path = strings.TrimSuffix(path, "/")
	}
	pat := strings.Split(strings.TrimPrefix(pattern, "/"), "/")
	seg := strings.Split(strings.TrimPrefix(path, "/"), "/")
	for _, s := range seg {
		// Empty and dot segments are never part of a documented path.
		if s == "" || s == "." || s == ".." {
			return false
		}
	}
	for i, p := range pat {
		if p == "**" && i == len(pat)-1 {
			return len(seg) >= i
		}
		if i >= len(seg) {
			return false
		}
		if strings.HasPrefix(p, "{") && strings.HasSuffix(p, "}") {
			continue
		}
		if p != seg[i] {
			return false
		}
	}
	return len(seg) == len(pat)
}

package engine

import (
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/anuclei/retaincheck/internal/jsonx"
)

// Findings the engine and the reader raise themselves. All but
// EngRecordedError, which is a note, are "unknown": each says why a request
// could not be judged.
const (
	InUnparseable  = "input.unparseable"
	InOversized    = "input.oversized"
	InDuplicateKey = "input.duplicate-key"
	InNoURL        = "input.no-url"
	InBadURL       = "input.bad-url"
	InNoMethod     = "input.no-method"
	InBadEnvelope  = "input.bad-envelope"

	EngNoPack         = "engine.no-pack"
	EngNoDeclaration  = "engine.no-declaration"
	EngEndpoint       = "engine.unrecognized-endpoint"
	EngBodyMissing    = "engine.body-missing"
	EngBodyNotJSON    = "engine.body-not-json"
	EngField          = "engine.unjudged-field"
	EngModel          = "engine.unrecognized-model"
	EngValue          = "engine.unrecognized-value"
	EngHeaderToken    = "engine.unrecognized-header-token"
	EngHeadersMissing = "engine.headers-not-recorded"
	EngNoEligibleRule = "engine.no-eligibility-rule"
	// EngContradicted is raised when a rule predicts a refusal and the
	// recorded response shows the provider served the request.
	EngContradicted = "engine.prediction-contradicted"
	// EngRecordedError notes that the provider answered with an error.
	EngRecordedError = "engine.recorded-error"
	// EngDeclContradicted is raised when the recorded response itself reports
	// an arrangement other than the one declared.
	EngDeclContradicted = "engine.declaration-contradicted"
	// EngDeclConfirmed notes that the recorded response reports the declared
	// arrangement.
	EngDeclConfirmed = "engine.declaration-confirmed"
	// EngSignalValue is raised when the response header that reports the
	// arrangement carries a value the pack does not list.
	EngSignalValue = "engine.unrecognized-arrangement-signal"
	// EngUnlistedField notes a body field the pack does not list, at an
	// endpoint whose provider accepts such fields.
	EngUnlistedField = "engine.unlisted-field"
)

// maxFindingsPerKind bounds how many unrecognized fields or values are
// listed for one request; a hostile line could otherwise carry millions.
const maxFindingsPerKind = 20

var builtinReason = map[string]string{
	InUnparseable:  "the line is not a single JSON object",
	InOversized:    "the line is longer than the limit and was not read (see --max-line-bytes)",
	InDuplicateKey: "a JSON object on this line repeats a key, so which value the provider used cannot be known",
	InNoURL:        "no URL was recorded; a body alone does not say where it was sent (pass --url only if you know)",
	InBadURL:       "the recorded URL is not an absolute http or https URL",
	InNoMethod:     "no HTTP method was recorded",
	InBadEnvelope:  "the method, headers or URL field has the wrong JSON type",

	EngNoPack: "no rule pack covers this host and path; if it is a gateway or proxy, the upstream provider's " +
		"terms may also apply, and a self-hosted model has no provider arrangement to check",
	EngNoDeclaration:  "no arrangement was declared for this host (--declare)",
	EngEndpoint:       "the method and path are not an endpoint this pack can judge",
	EngBodyMissing:    "this endpoint is judged by its body, and no body was recorded",
	EngBodyNotJSON:    "this endpoint is judged by its body, and the recorded body is not a JSON object",
	EngField:          "a top-level body field is not one this pack can judge",
	EngModel:          "the model is missing or is not one this pack lists",
	EngValue:          "a listed item has a type this pack does not list",
	EngHeaderToken:    "a feature header carries a token this pack does not list",
	EngHeadersMissing: "headers were not recorded, and this pack must see a feature header to judge a request",
	EngNoEligibleRule: "no rule says this endpoint is covered under the declared arrangement",
	EngContradicted: "a rule says the provider refuses this request, but the recorded response was a success; " +
		"either the declaration is wrong or the rule is, and if it is the rule please report it",
	EngRecordedError: "the recorded response was an error, so the provider did not serve this request; " +
		"it is judged as if it had been sent successfully",
	EngDeclContradicted: "the recorded response reports a different arrangement from the one declared; the request " +
		"was judged under the declared one, so its verdict cannot stand. Correct the declaration and scan again",
	EngDeclConfirmed: "the recorded response reports the arrangement that was declared",
	EngSignalValue: "the response header in which this provider reports the arrangement carries a value this " +
		"pack does not list",
	EngUnlistedField: "a top-level body field is not one this pack lists; this provider accepts fields its " +
		"reference does not list, so the field is reported here and not judged",
}

// Record is one recorded request as the reader hands it to the engine.
type Record struct {
	Line int
	// Problems are input.* findings raised while reading the line. Stop is
	// set when nothing more can be judged.
	Problems []string
	Stop     bool

	Method string // upper case
	Host   string // lower case, no port
	Path   string

	HeadersRecorded bool
	// Headers maps lower-case names to every value recorded.
	Headers map[string][]string

	BodyRecorded bool
	// Body is nil when the recorded body was not JSON.
	Body *jsonx.Value

	// Status is the HTTP status of the recorded response, or 0 when no
	// response was recorded. It is the one thing the provider itself says
	// about a request, so it is used to check the rules, never to excuse one.
	Status int
	// ResponseHeaders maps lower-case names to every value recorded on the
	// response, or is nil when none were. Like Status they are the
	// provider's own word, and are read only for a header a pack names.
	ResponseHeaders map[string][]string
}

// Declarations are what the user states about each host.
type Declarations struct {
	Arrangement map[string]string            // host -> arrangement
	Facts       map[string]map[string]string // host -> fact -> value
}

// Finding is one thing noticed about one request.
type Finding struct {
	ID      string `json:"id"`
	Verdict string `json:"verdict"`
	// Where is a position, never content: "body field 3", "tools[2].type".
	Where   string `json:"where,omitempty"`
	Reason  string `json:"reason"`
	Kept    *Kept  `json:"kept,omitempty"`
	Action  string `json:"provider_action,omitempty"`
	Source  string `json:"source_url,omitempty"`
	Section string `json:"source_section,omitempty"`
	Checked string `json:"checked,omitempty"`
}

// Result is the judgement of one request.
type Result struct {
	Line        int       `json:"line"`
	Verdict     string    `json:"verdict"`
	Host        string    `json:"host,omitempty"`
	Pack        string    `json:"pack,omitempty"`
	API         string    `json:"api,omitempty"`
	Arrangement string    `json:"arrangement,omitempty"`
	Endpoint    string    `json:"endpoint,omitempty"`
	Model       string    `json:"model,omitempty"`
	Findings    []Finding `json:"findings"`
	// OKApartFromHeaders is set when the only thing in the way of "ok" is
	// that headers were not recorded.
	OKApartFromHeaders bool `json:"ok_apart_from_unrecorded_headers,omitempty"`
}

// Engine holds the loaded packs.
type Engine struct{ packs []*Pack }

// New checks that no two packs claim the same host and path prefix.
func New(packs []*Pack) (*Engine, error) {
	seen := map[string]string{}
	for _, p := range packs {
		for _, h := range p.Hosts {
			k := h + " " + p.PathPrefix
			if other, dup := seen[k]; dup {
				return nil, fmt.Errorf("packs %s and %s both claim host %s", other, p.ID, h)
			}
			seen[k] = p.ID
		}
	}
	return &Engine{packs: packs}, nil
}

// Packs returns the loaded packs.
func (e *Engine) Packs() []*Pack { return e.packs }

// PacksForHost returns the packs that cover a host.
func (e *Engine) PacksForHost(host string) []*Pack {
	var out []*Pack
	for _, p := range e.packs {
		if slices.Contains(p.Hosts, host) {
			out = append(out, p)
		}
	}
	return out
}

// pick returns the pack for a host and path: the one with the longest
// matching path prefix.
func (e *Engine) pick(host, path string) *Pack {
	var best *Pack
	for _, p := range e.packs {
		if !slices.Contains(p.Hosts, host) || !strings.HasPrefix(path, p.PathPrefix) {
			continue
		}
		if best == nil || len(p.PathPrefix) > len(best.PathPrefix) {
			best = p
		}
	}
	return best
}

func unknown(id, where string) Finding {
	return Finding{ID: id, Verdict: VerdictUnknown, Where: where, Reason: builtinReason[id]}
}

// Evaluate judges one record.
func (e *Engine) Evaluate(rec Record, decl Declarations) Result {
	res := Result{Line: rec.Line, Findings: []Finding{}}
	add := func(f Finding) { res.Findings = append(res.Findings, f) }
	for _, id := range rec.Problems {
		add(unknown(id, ""))
	}
	if rec.Stop {
		return finish(res)
	}

	pack := e.pick(rec.Host, rec.Path)
	if pack == nil {
		add(unknown(EngNoPack, ""))
		return finish(res)
	}
	// From here on the host is one the pack names, so it is safe to print.
	res.Host, res.Pack, res.API = rec.Host, pack.ID, pack.API

	arr := decl.Arrangement[res.Host]
	if _, ok := pack.Arrangements[arr]; !ok {
		add(unknown(EngNoDeclaration, ""))
		return finish(res)
	}
	res.Arrangement = arr
	checkSignal(pack, arr, rec.ResponseHeaders, add)

	var ep *Endpoint
	for i := range pack.Endpoints {
		c := &pack.Endpoints[i]
		if (slices.Contains(c.Methods, "*") || slices.Contains(c.Methods, rec.Method)) && matchPath(c.Path, rec.Path) {
			ep = c
			break
		}
	}
	if ep == nil {
		add(unknown(EngEndpoint, ""))
		return finish(res)
	}
	res.Endpoint = ep.ID

	if len(pack.Headers) > 0 {
		if !rec.HeadersRecorded {
			add(unknown(EngHeadersMissing, ""))
		}
		for _, hs := range pack.Headers {
			n := 0
			for _, val := range rec.Headers[hs.Name] {
				for _, tok := range strings.Split(val, hs.Split) {
					tok = strings.TrimSpace(tok)
					if tok == "" {
						continue
					}
					n++
					if !slices.Contains(pack.Vocab[hs.Vocab], tok) {
						add(unknown(EngHeaderToken, "header "+hs.Name+", token "+strconv.Itoa(n)))
					}
				}
			}
		}
	}

	var body *jsonx.Value
	if ep.Body == "json" {
		switch {
		case !rec.BodyRecorded:
			add(unknown(EngBodyMissing, ""))
		case rec.Body == nil || rec.Body.Kind != jsonx.Object:
			add(unknown(EngBodyNotJSON, ""))
		default:
			body = rec.Body
			res.Model = checkBody(pack, ep, body, add)
		}
	}

	facts := decl.Facts[res.Host]
	for i := range pack.Rules {
		r := &pack.Rules[i]
		if r.Arrangement != arr || (len(r.Endpoints) > 0 && !slices.Contains(r.Endpoints, ep.ID)) {
			continue
		}
		if len(r.Methods) > 0 && !slices.Contains(r.Methods, rec.Method) {
			continue
		}
		if !whenHolds(r.When, facts) {
			continue
		}
		if r.Match != nil && (body == nil || !r.Match.eval(body)) {
			continue
		}
		add(Finding{
			ID: r.ID, Verdict: r.Verdict, Reason: r.Reason, Kept: r.Kept, Action: actionText[r.Action],
			Source: r.Source.URL, Section: r.Source.Section, Checked: r.Checked,
		})
	}
	if rec.Status >= 400 && rec.Status <= 599 {
		add(Finding{ID: EngRecordedError, Verdict: VerdictNote, Reason: builtinReason[EngRecordedError]})
	}
	if rec.Status >= 200 && rec.Status <= 299 {
		// The provider served it, so any "blocked" here is known to be
		// wrong. Keep the finding, so the rule is named, but as unknown.
		contradicted := false
		for i := range res.Findings {
			if res.Findings[i].Verdict == VerdictBlocked {
				res.Findings[i].Verdict = VerdictUnknown
				contradicted = true
			}
		}
		if contradicted {
			add(unknown(EngContradicted, ""))
		}
	}
	return finish(res)
}

func whenHolds(when map[string][]string, facts map[string]string) bool {
	for fact, allowed := range when {
		if !slices.Contains(allowed, facts[fact]) {
			return false
		}
	}
	return true
}

// checkSignal compares the declared arrangement with the one the provider
// reports in a response header, when the pack names such a header and the
// response was recorded with it. Nothing from the header is printed: a
// finding names an arrangement only by the pack's own word for it.
func checkSignal(pack *Pack, declared string, headers map[string][]string, add func(Finding)) {
	sig := pack.Signal
	if sig == nil {
		return
	}
	vals := headers[sig.Name]
	if len(vals) == 0 {
		return
	}
	with := func(f Finding) Finding {
		f.Source, f.Section, f.Checked = sig.Source.URL, sig.Source.Section, pack.Checked
		return f
	}
	confirmed := true
	for _, raw := range vals {
		reported, ok := sig.Values[strings.ToLower(strings.TrimSpace(raw))]
		switch {
		case !ok:
			add(with(unknown(EngSignalValue, "")))
			return
		case reported != declared:
			add(with(unknown(EngDeclContradicted, "the response reports: "+reported)))
			confirmed = false
		}
	}
	if confirmed {
		add(with(Finding{ID: EngDeclConfirmed, Verdict: VerdictNote, Reason: builtinReason[EngDeclConfirmed]}))
	}
}

// checkBody raises a finding for everything in the body the pack cannot
// judge, and returns the model name when it is one the pack lists.
func checkBody(pack *Pack, ep *Endpoint, body *jsonx.Value, add func(Finding)) string {
	capped := func(id, where string, n *int) {
		*n++
		if *n <= maxFindingsPerKind {
			add(unknown(id, where))
		}
	}
	nField, nValue := 0, 0
	for i, k := range body.Keys {
		if slices.Contains(ep.Fields, k) {
			continue
		}
		where := "body field " + strconv.Itoa(i+1)
		if ep.UnlistedFields == UnlistedAccepted {
			if nField++; nField <= maxFindingsPerKind {
				add(Finding{ID: EngUnlistedField, Verdict: VerdictNote, Where: where, Reason: builtinReason[EngUnlistedField]})
			}
			continue
		}
		capped(EngField, where, &nField)
	}
	model := ""
	if ep.Model != nil {
		v, ok := body.Lookup(ep.Model.Path)
		name := ""
		if ok && v.Kind == jsonx.String {
			name = v.S
			if ep.Model.Trim {
				name = strings.TrimSpace(name)
			}
		}
		if ok && v.Kind == jsonx.String && slices.Contains(pack.Vocab[ep.Model.Vocab], name) {
			// Safe to name: it is one of the pack's own model names.
			model = name
		} else {
			add(unknown(EngModel, ""))
		}
	}
	for _, vs := range ep.Values {
		arr, ok := body.Lookup(vs.Array)
		if !ok || arr.Kind == jsonx.Null {
			continue
		}
		if arr.Kind != jsonx.Array {
			capped(EngValue, vs.Array, &nValue)
			continue
		}
		for i, el := range arr.Arr {
			where := vs.Array + "[" + strconv.Itoa(i) + "]." + vs.Key
			if el.Kind != jsonx.Object {
				capped(EngValue, where, &nValue)
				continue
			}
			kv, has := el.Obj[vs.Key]
			if !has || kv.Kind == jsonx.Null {
				if !vs.MissingOK {
					capped(EngValue, where, &nValue)
				}
				continue
			}
			if kv.Kind != jsonx.String || !slices.Contains(pack.Vocab[vs.Vocab], kv.S) {
				capped(EngValue, where, &nValue)
			}
		}
	}
	return model
}

// finish turns findings into the request's verdict. "ok" needs a rule that
// says so and nothing else in the way; absence of findings is never enough.
func finish(res Result) Result {
	var blocked, outside, unk, ok bool
	onlyHeaders := true
	for _, f := range res.Findings {
		switch f.Verdict {
		case VerdictBlocked:
			blocked = true
		case VerdictOutside:
			outside = true
		case VerdictUnknown:
			unk = true
			if f.ID != EngHeadersMissing {
				onlyHeaders = false
			}
		case VerdictOK:
			ok = true
		}
	}
	if !ok && !blocked && !outside && !unk {
		res.Findings = append(res.Findings, unknown(EngNoEligibleRule, ""))
		unk, onlyHeaders = true, false
	}
	switch {
	case blocked:
		res.Verdict = VerdictBlocked
	case outside:
		res.Verdict = VerdictOutside
	case unk:
		res.Verdict = VerdictUnknown
		res.OKApartFromHeaders = ok && onlyHeaders
	default:
		res.Verdict = VerdictOK
	}
	return res
}

// StaleWarnings lists packs holding rules checked more than maxAge ago.
func (e *Engine) StaleWarnings(now time.Time, maxAge time.Duration) []string {
	var out []string
	for _, p := range e.packs {
		oldest, n := "", 0
		for _, r := range p.Rules {
			t, err := time.Parse(DateLayout, r.Checked)
			if err != nil || now.Sub(t) <= maxAge {
				continue
			}
			n++
			if oldest == "" || r.Checked < oldest {
				oldest = r.Checked
			}
		}
		if n > 0 {
			out = append(out, fmt.Sprintf("pack %s: %d of %d rules were last checked more than %d days ago (oldest %s); "+
				"the provider's documentation may have changed since", p.ID, n, len(p.Rules), int(maxAge.Hours()/24), oldest))
		}
	}
	sort.Strings(out)
	return out
}

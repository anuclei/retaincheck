package engine

// The pack used here is made up. It exists to show that the engine needs
// nothing from any real provider, and every fixture is synthetic.

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/anuclei/retaincheck/internal/jsonx"
)

const packA = `{
  "id": "example-a", "title": "Example A", "api": "Example API A", "hosts": ["api.example.test"],
  "path_prefix": "/a/", "checked": "2026-01-10",
  "arrangements": {"no-keep": "nothing is kept"}, "standard": "no-keep",
  "facts": {"waiver": {"about": "an approved waiver", "values": {"yes": "approved", "no": "not approved"}}},
  "headers": [{"name": "x-features", "split": ",", "vocab": "features"}],
  "vocab": {"models": ["m-1", "m-2"], "kinds": ["plain", "tool_20260101", "tool_20260301"], "features": ["f-1"]},
  "endpoints": [
    {"id": "talk", "methods": ["POST"], "path": "/a/talk", "body": "json", "fields": ["model", "items", "keep", "opts"],
     "model": {"path": "model", "vocab": "models"},
     "values": [{"array": "items", "key": "kind", "vocab": "kinds", "missing_ok": true}]},
    {"id": "store", "methods": ["*"], "path": "/a/store/**", "body": "opaque"},
    {"id": "thing", "methods": ["GET"], "path": "/a/things/{id}/part", "body": "opaque"},
    {"id": "orphan", "methods": ["POST"], "path": "/a/orphan", "body": "opaque"}
  ],
  "rules": [
    {"id": "a.talk", "arrangement": "no-keep", "endpoints": ["talk"], "verdict": "ok", "action": "none",
     "reason": "talking is covered by the arrangement", "kept": {"what": "the conversation", "period": "up to 7 days", "days": 7, "stop": "ask for a waiver"}, "source": {"url": "https://example.test/doc", "section": "s"}},
    {"id": "a.store", "arrangement": "no-keep", "endpoints": ["store"], "methods": ["PUT", "DELETE"], "verdict": "outside", "action": "retains",
     "reason": "the store keeps what it is given", "kept": {"what": "stored things", "period": "until deleted", "days": 0, "open_ended": true}, "source": {"url": "https://example.test/doc", "section": "s"}},
    {"id": "a.thing", "arrangement": "no-keep", "endpoints": ["thing"], "verdict": "ok", "action": "none",
     "reason": "reading a part keeps nothing", "kept": {"what": "nothing", "period": "not kept", "days": 0}, "source": {"url": "https://example.test/doc", "section": "s"}},
    {"id": "a.keep-default", "arrangement": "no-keep", "endpoints": ["talk"], "verdict": "outside", "action": "retains",
     "match": {"not": {"eq": {"path": "keep", "value": false}}},
     "reason": "keeping is on unless it is switched off", "kept": {"what": "kept items", "period": "90 days", "days": 90}, "source": {"url": "https://example.test/doc", "section": "s"}},
    {"id": "a.new-tool", "arrangement": "no-keep", "endpoints": ["talk"], "verdict": "blocked", "action": "refuses",
     "when": {"waiver": ["no", ""]},
     "match": {"elem": {"path": "items", "where": {"version_ge": {"path": "kind", "prefix": "tool_", "min": 20260201}}}},
     "reason": "newer tools are refused without a waiver", "source": {"url": "https://example.test/doc", "section": "s"}, "checked": "2025-06-01"},
    {"id": "a.opts", "arrangement": "no-keep", "endpoints": ["talk"], "verdict": "note", "action": "alters",
     "match": {"any": [{"nonempty": "opts.list"}, {"in": {"path": "opts.mode", "values": ["x", 2]}}]},
     "reason": "these options are silently changed", "source": {"url": "https://example.test/doc", "section": "s"}}
  ]
}`

// packB shares packA's host under a different path, with different terms.
const packB = `{
  "id": "example-b", "title": "Example B", "api": "Example API B", "hosts": ["api.example.test"],
  "path_prefix": "/b/", "checked": "2026-01-10",
  "arrangements": {"sealed": "kept sealed"}, "standard": "sealed",
  "endpoints": [{"id": "talk", "methods": ["POST"], "path": "/b/talk", "body": "opaque"}],
  "rules": [{"id": "b.talk", "arrangement": "sealed", "verdict": "outside", "action": "retains",
     "reason": "this API keeps everything it is sent", "kept": {"what": "everything sent", "period": "until deleted", "days": 0, "open_ended": true, "holder": "a third party"}, "source": {"url": "https://example.test/doc", "section": "s"}}]
}`

func testEngine(t *testing.T) *Engine {
	t.Helper()
	var ps []*Pack
	for _, src := range []string{packA, packB} {
		p, err := LoadPack([]byte(src))
		if err != nil {
			t.Fatal(err)
		}
		ps = append(ps, p)
	}
	e, err := New(ps)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func rec(method, path, body string) Record {
	r := Record{Line: 1, Method: method, Host: "api.example.test", Path: path, HeadersRecorded: true, Headers: map[string][]string{}}
	if body != "" {
		v, _, err := jsonx.Parse([]byte(body))
		if err != nil {
			panic(err)
		}
		r.BodyRecorded, r.Body = true, v
	}
	return r
}

func declared(arr string, facts map[string]string) Declarations {
	return Declarations{Arrangement: map[string]string{"api.example.test": arr}, Facts: map[string]map[string]string{"api.example.test": facts}}
}

func has(res Result, id string) bool {
	for _, f := range res.Findings {
		if f.ID == id {
			return true
		}
	}
	return false
}

func TestVerdicts(t *testing.T) {
	e := testEngine(t)
	d := declared("no-keep", map[string]string{"waiver": "no"})
	cases := []struct {
		name    string
		r       Record
		verdict string
		with    []string
		without []string
	}{
		{"eligible", rec("POST", "/a/talk", `{"model":"m-1","keep":false}`), VerdictOK, []string{"a.talk"}, []string{"a.keep-default"}},
		// An omitted field can be the problem.
		{"default is on", rec("POST", "/a/talk", `{"model":"m-1"}`), VerdictOutside, []string{"a.keep-default"}, nil},
		{"explicitly on", rec("POST", "/a/talk", `{"model":"m-1","keep":true}`), VerdictOutside, []string{"a.keep-default"}, nil},
		{"endpoint alone", rec("DELETE", "/a/store/x/y", ""), VerdictOutside, []string{"a.store"}, nil},
		{"endpoint itself", rec("PUT", "/a/store", ""), VerdictOutside, []string{"a.store"}, nil},
		{"look-alike path", rec("PUT", "/a/storex", ""), VerdictUnknown, []string{EngEndpoint}, []string{"a.store"}},
		// A rule limited to some methods says nothing about the others.
		{"method outside the rule", rec("GET", "/a/store/x", ""), VerdictUnknown, []string{EngNoEligibleRule}, []string{"a.store"}},
		{"one segment", rec("GET", "/a/things/77/part", ""), VerdictOK, []string{"a.thing"}, nil},
		{"two segments", rec("GET", "/a/things/7/7/part", ""), VerdictUnknown, []string{EngEndpoint}, nil},
		{"dot segments", rec("PUT", "/a/talk/../store", ""), VerdictUnknown, []string{EngEndpoint}, []string{"a.store"}},
		{"wrong method", rec("GET", "/a/talk", ""), VerdictUnknown, []string{EngEndpoint}, nil},
		{"version in range", rec("POST", "/a/talk", `{"model":"m-1","keep":false,"items":[{"kind":"plain"},{"kind":"tool_20260301"}]}`), VerdictBlocked, []string{"a.new-tool"}, nil},
		{"version before range", rec("POST", "/a/talk", `{"model":"m-1","keep":false,"items":[{"kind":"tool_20260101"}]}`), VerdictOK, nil, []string{"a.new-tool"}},
		// Inside the documented range but not a listed identifier: both are said.
		{"unlisted later version", rec("POST", "/a/talk", `{"model":"m-1","keep":false,"items":[{"kind":"tool_20270101"}]}`), VerdictBlocked, []string{"a.new-tool", EngValue}, nil},
		// A string that merely starts the same way is not in the range.
		{"loose prefix", rec("POST", "/a/talk", `{"model":"m-1","keep":false,"items":[{"kind":"tool_20260301_x"}]}`), VerdictUnknown, []string{EngValue}, []string{"a.new-tool"}},
		{"item without kind", rec("POST", "/a/talk", `{"model":"m-1","keep":false,"items":[{"name":"mine"}]}`), VerdictOK, nil, []string{EngValue}},
		{"item of wrong type", rec("POST", "/a/talk", `{"model":"m-1","keep":false,"items":["tool_20260301"]}`), VerdictUnknown, []string{EngValue}, nil},
		{"items not a list", rec("POST", "/a/talk", `{"model":"m-1","keep":false,"items":{"kind":"plain"}}`), VerdictUnknown, []string{EngValue}, nil},
		{"unlisted model", rec("POST", "/a/talk", `{"model":"m-3","keep":false}`), VerdictUnknown, []string{EngModel}, nil},
		{"model of wrong type", rec("POST", "/a/talk", `{"model":["m-1"],"keep":false}`), VerdictUnknown, []string{EngModel}, nil},
		{"no model", rec("POST", "/a/talk", `{"keep":false}`), VerdictUnknown, []string{EngModel}, nil},
		{"unlisted field", rec("POST", "/a/talk", `{"model":"m-1","keep":false,"extra":1}`), VerdictUnknown, []string{EngField}, nil},
		{"no body", rec("POST", "/a/talk", ""), VerdictUnknown, []string{EngBodyMissing}, nil},
		{"body is a list", rec("POST", "/a/talk", `[1]`), VerdictUnknown, []string{EngBodyNotJSON}, nil},
		{"note only", rec("POST", "/a/talk", `{"model":"m-1","keep":false,"opts":{"mode":2.0}}`), VerdictOK, []string{"a.opts"}, nil},
		{"note near-miss", rec("POST", "/a/talk", `{"model":"m-1","keep":false,"opts":{"mode":"2","list":[]}}`), VerdictOK, nil, []string{"a.opts"}},
		// An endpoint the pack lists but no rule calls eligible is not ok.
		{"no eligibility rule", rec("POST", "/a/orphan", ""), VerdictUnknown, []string{EngNoEligibleRule}, nil},
	}
	for _, c := range cases {
		res := e.Evaluate(c.r, d)
		if res.Verdict != c.verdict {
			t.Errorf("%s: verdict %s, want %s (%+v)", c.name, res.Verdict, c.verdict, res.Findings)
		}
		for _, id := range c.with {
			if !has(res, id) {
				t.Errorf("%s: missing %s (%+v)", c.name, id, res.Findings)
			}
		}
		for _, id := range c.without {
			if has(res, id) {
				t.Errorf("%s: %s must not be raised", c.name, id)
			}
		}
	}
}

func TestFactsGateRules(t *testing.T) {
	e := testEngine(t)
	r := rec("POST", "/a/talk", `{"model":"m-1","keep":false,"items":[{"kind":"tool_20260301"}]}`)
	for facts, want := range map[string]string{"yes": VerdictOK, "no": VerdictBlocked, "": VerdictBlocked} {
		f := map[string]string{}
		if facts != "" {
			f["waiver"] = facts
		}
		if got := e.Evaluate(r, declared("no-keep", f)).Verdict; got != want {
			t.Errorf("waiver %q: verdict %s, want %s", facts, got, want)
		}
	}
}

// One host can serve two APIs under different terms; the path picks the pack.
func TestPackIsChosenByHostAndPath(t *testing.T) {
	e := testEngine(t)
	d := Declarations{Arrangement: map[string]string{"api.example.test": "sealed"}}
	if res := e.Evaluate(rec("POST", "/b/talk", ""), d); res.Pack != "example-b" || res.Verdict != VerdictOutside {
		t.Errorf("want example-b outside, got %+v", res)
	}
	// "sealed" is not an arrangement of the other pack on the same host.
	if res := e.Evaluate(rec("POST", "/a/talk", `{"model":"m-1"}`), d); res.Pack != "example-a" || !has(res, EngNoDeclaration) {
		t.Errorf("want example-a with no usable declaration, got %+v", res)
	}
	if res := e.Evaluate(rec("POST", "/c/talk", ""), d); res.Pack != "" || !has(res, EngNoPack) || res.Host != "" {
		t.Errorf("a path outside every pack must have no pack, got %+v", res)
	}
	other := rec("POST", "/a/talk", `{"model":"m-1"}`)
	other.Host = "api.example.test.evil.invalid"
	if res := e.Evaluate(other, d); !has(res, EngNoPack) || res.Host != "" {
		t.Errorf("a host that only starts the same must have no pack, got %+v", res)
	}
}

func TestHeaderTokensAndMissingHeaders(t *testing.T) {
	e := testEngine(t)
	d := declared("no-keep", nil)
	r := rec("POST", "/a/talk", `{"model":"m-1","keep":false}`)
	r.Headers["x-features"] = []string{"f-1, f-1", " f-9 "}
	res := e.Evaluate(r, d)
	if res.Verdict != VerdictUnknown || !has(res, EngHeaderToken) || res.OKApartFromHeaders {
		t.Errorf("an unlisted header token must be unknown, got %+v", res)
	}
	r.Headers, r.HeadersRecorded = nil, false
	res = e.Evaluate(r, d)
	if res.Verdict != VerdictUnknown || !res.OKApartFromHeaders {
		t.Errorf("unrecorded headers: want unknown and ok-apart-from-headers, got %+v", res)
	}
	// Something else in the way means it is not "ok apart from headers".
	bad := rec("POST", "/a/talk", `{"model":"m-9","keep":false}`)
	bad.HeadersRecorded = false
	if res := e.Evaluate(bad, d); res.OKApartFromHeaders {
		t.Errorf("an unlisted model is not ok apart from headers: %+v", res)
	}
}

func TestNothingFromTheRequestIsCopiedIntoAResult(t *testing.T) {
	e := testEngine(t)
	const secret = "SECRETVALUE"
	r := rec("POST", "/a/talk", `{"model":"`+secret+`","`+secret+`":1,"items":[{"kind":"`+secret+`"}]}`)
	r.Headers["x-features"] = []string{secret}
	res := e.Evaluate(r, declared("no-keep", nil))
	whole, err := json.Marshal(res)
	if err != nil || strings.Contains(string(whole), secret) {
		t.Errorf("the result carries input content (err %v): %s", err, whole)
	}
	if res.Model != "" {
		t.Errorf("an unlisted model must not be named, got %q", res.Model)
	}
}

func TestExitCodeAndStaleWarnings(t *testing.T) {
	rep := NewReport()
	if rep.ExitCode() != ExitUnknown {
		t.Errorf("an empty report must not pass, got %d", rep.ExitCode())
	}
	rep.Add(Result{Verdict: VerdictOK})
	if rep.ExitCode() != ExitOK {
		t.Errorf("all ok: got %d", rep.ExitCode())
	}
	rep.Add(Result{Verdict: VerdictUnknown})
	if rep.ExitCode() != ExitUnknown {
		t.Errorf("unknown never passes: got %d", rep.ExitCode())
	}
	rep.Add(Result{Verdict: VerdictBlocked})
	if rep.ExitCode() != ExitFound {
		t.Errorf("found wins: got %d", rep.ExitCode())
	}

	e := testEngine(t)
	at := time.Date(2026, 1, 20, 0, 0, 0, 0, time.UTC)
	w := e.StaleWarnings(at, 45*24*time.Hour)
	if len(w) != 1 || !strings.Contains(w[0], "pack example-a: 1 of 6 rules") || !strings.Contains(w[0], "oldest 2025-06-01") {
		t.Errorf("want one warning about the one old rule, got %v", w)
	}
	if w := e.StaleWarnings(at.AddDate(1, 0, 0), 45*24*time.Hour); len(w) != 2 {
		t.Errorf("a year on, both packs are stale, got %v", w)
	}
}

// The summary of what is kept is the report's main answer: longest first,
// counted once per request, and silent about requests that would be refused.
func TestKeptSummary(t *testing.T) {
	e := testEngine(t)
	d := declared("no-keep", map[string]string{"waiver": "no"})
	rep := NewReport()
	for _, r := range []Record{
		rec("POST", "/a/talk", `{"model":"m-1","keep":false}`),
		rec("POST", "/a/talk", `{"model":"m-1","keep":false}`),
		rec("POST", "/a/talk", `{"model":"m-1"}`),                                                 // also kept 90 days
		rec("PUT", "/a/store/x", ""),                                                              // until deleted
		rec("POST", "/a/talk", `{"model":"m-1","keep":false,"items":[{"kind":"tool_20260301"}]}`), // blocked: nothing kept
		rec("POST", "/a/talk", `{"model":"m-9","keep":false}`),                                    // unknown: not counted
	} {
		rep.Add(e.Evaluate(r, d))
	}
	rep.Finish(e, d)
	var got []string
	for _, row := range rep.Kept {
		got = append(got, row.Period+"="+strconv.Itoa(row.Requests))
	}
	// The blocked request and the unknown one are not counted: only judged
	// requests are, so the note under the summary is true.
	if want := "until deleted=1,90 days=1,up to 7 days=3"; strings.Join(got, ",") != want {
		t.Errorf("kept summary %v, want %s", got, want)
	}
	if rep.Kept[2].Stop != "ask for a waiver" || rep.Kept[0].Rule != "a.store" || rep.Kept[0].Source == "" {
		t.Errorf("a row must carry how to stop it, its rule and its source: %+v", rep.Kept)
	}
	var out strings.Builder
	rep.PrintText(&out, "synthetic", e, d)
	for _, want := range []string{"WHAT IS KEPT", "until deleted: stored things (1 request)", "up to 7 days: the conversation (3 requests)", "to stop: ask for a waiver",
		"FINDINGS", "2 requests that could not be judged or would be refused are not counted above."} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("text report lacks %q:\n%s", want, out.String())
		}
	}
	if _, err := LoadPack([]byte(strings.Replace(packB, `"kept": {"what": "everything sent"`, `"kept_": {"what": "everything sent"`, 1))); err == nil {
		t.Error("an outside rule that does not say what is kept must be rejected")
	}
}

// The recorded response is the provider's own word on a request. A success
// where a rule predicted a refusal means the rule or the declaration is wrong.
func TestRecordedStatusChecksPredictions(t *testing.T) {
	e := testEngine(t)
	d := declared("no-keep", map[string]string{"waiver": "no"})
	blockedReq := rec("POST", "/a/talk", `{"model":"m-1","keep":false,"items":[{"kind":"tool_20260301"}]}`)
	if res := e.Evaluate(blockedReq, d); res.Verdict != VerdictBlocked || has(res, EngContradicted) {
		t.Errorf("no response recorded: want blocked, got %+v", res)
	}
	blockedReq.Status = 400
	if res := e.Evaluate(blockedReq, d); res.Verdict != VerdictBlocked || !has(res, EngRecordedError) || has(res, EngContradicted) {
		t.Errorf("refused as predicted: want blocked with a note, got %+v", res)
	}
	blockedReq.Status = 200
	if res := e.Evaluate(blockedReq, d); res.Verdict != VerdictUnknown || !has(res, EngContradicted) {
		t.Errorf("served although a rule said refused: want unknown, got %+v", res)
	}
	// An error response excuses nothing: the request is judged as sent.
	outsideReq := rec("PUT", "/a/store/x", "")
	outsideReq.Status = 500
	if res := e.Evaluate(outsideReq, d); res.Verdict != VerdictOutside || !has(res, EngRecordedError) {
		t.Errorf("want outside with a note, got %+v", res)
	}
	okReq := rec("POST", "/a/talk", `{"model":"m-1","keep":false}`)
	okReq.Status = 200
	if res := e.Evaluate(okReq, d); res.Verdict != VerdictOK || has(res, EngRecordedError) {
		t.Errorf("want plain ok, got %+v", res)
	}
}

// One rule can be right for one request and contradicted for another. The
// report must show both outcomes, each under its own verdict, and say where
// an unrecognized item sits.
func TestFindingsAreGroupedByVerdictAndSayWhere(t *testing.T) {
	e := testEngine(t)
	d := declared("no-keep", map[string]string{"waiver": "no"})
	rep := NewReport()
	refused := rec("POST", "/a/talk", `{"model":"m-1","keep":false,"items":[{"kind":"tool_20260301"}]}`)
	served := refused
	served.Line, served.Status = 2, 200
	odd := rec("POST", "/a/talk", `{"model":"m-1","keep":false,"extra":1,"items":[{"kind":"nope"}]}`)
	odd.Line = 3
	for _, r := range []Record{refused, served, odd} {
		rep.Add(e.Evaluate(r, d))
	}
	rep.Finish(e, d)
	var out strings.Builder
	rep.PrintText(&out, "synthetic", e, d)
	for _, want := range []string{"blocked 1, unknown 2", "BLOCKED a.new-tool — 1 request, line 1", "UNKNOWN a.new-tool — 1 request, line 2",
		"where: body field 3", "where: items[0].kind"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("text report lacks %q:\n%s", want, out.String())
		}
	}
	if rep.Declared["api.example.test"] != "no-keep" {
		t.Errorf("the report must record what was declared: %+v", rep.Declared)
	}
}

func TestPackValidation(t *testing.T) {
	bad := map[string]string{
		"unknown key":         strings.Replace(packB, `"id": "example-b"`, `"id": "example-b", "hots": []`, 1),
		"no source":           strings.Replace(packB, `"url": "https://example.test/doc"`, `"url": ""`, 1),
		"unknown verdict":     strings.Replace(packB, `"verdict": "outside"`, `"verdict": "fine"`, 1),
		"unknown arrangement": strings.Replace(packB, `"arrangement": "sealed"`, `"arrangement": "zdr"`, 1),
		"bad date":            strings.Replace(packB, `"checked": "2026-01-10"`, `"checked": "last week"`, 1),
		"host with a path":    strings.Replace(packB, `"hosts": ["api.example.test"]`, `"hosts": ["api.example.test/x"]`, 1),
		"two conditions":      strings.Replace(packA, `{"not": {"eq": {"path": "keep", "value": false}}}`, `{"exists": "a", "nonempty": "b"}`, 1),
		"lower-case method":   strings.Replace(packA, `"methods": ["PUT", "DELETE"], "verdict"`, `"methods": ["put"], "verdict"`, 1),
		"unknown fact value":  strings.Replace(packA, `"when": {"waiver": ["no", ""]}`, `"when": {"waiver": ["maybe"]}`, 1),
	}
	for name, src := range bad {
		if _, err := LoadPack([]byte(src)); err == nil {
			t.Errorf("%s: the pack must be rejected", name)
		}
	}
	p1, _ := LoadPack([]byte(packB))
	p2, _ := LoadPack([]byte(packB))
	if _, err := New([]*Pack{p1, p2}); err == nil {
		t.Error("two packs claiming the same host and path must be rejected")
	}
}

// packC has a response header that reports the arrangement, an endpoint
// whose provider accepts unlisted fields, and a model name that may be padded.
const packC = `{
  "id": "example-c", "title": "Example C", "api": "Example API C", "hosts": ["c.example.test"], "checked": "2026-01-10",
  "arrangements": {"no-keep": "nothing is kept", "keeps": "kept for a while"}, "standard": "keeps",
  "arrangement_header": {"name": "x-kept", "values": {"no": "no-keep", "yes": "keeps"}, "source": {"url": "https://example.test/doc", "section": "header"}},
  "vocab": {"models": ["m-1"]},
  "endpoints": [
    {"id": "loose", "methods": ["POST"], "path": "/loose", "body": "json", "fields": ["model"], "unlisted_fields": "accepted", "model": {"path": "model", "vocab": "models", "trim": true}},
    {"id": "strict", "methods": ["POST"], "path": "/strict", "body": "json", "fields": ["model"], "model": {"path": "model", "vocab": "models"}}
  ],
  "rules": [
    {"id": "c.no-keep", "arrangement": "no-keep", "verdict": "ok", "action": "none", "reason": "r", "kept": {"what": "nothing", "period": "not kept", "days": 0}, "source": {"url": "https://example.test/doc", "section": "s"}},
    {"id": "c.keeps", "arrangement": "keeps", "verdict": "ok", "action": "retains", "reason": "r", "kept": {"what": "things", "period": "7 days", "days": 7}, "source": {"url": "https://example.test/doc", "section": "s"}}
  ]
}`

func TestResponseHeaderUnlistedFieldsAndPaddedModel(t *testing.T) {
	p, err := LoadPack([]byte(packC))
	if err != nil {
		t.Fatal(err)
	}
	e, err := New([]*Pack{p})
	if err != nil {
		t.Fatal(err)
	}
	const secret = "ZQXSECRET"
	judge := func(path, body, arr string, respHeaders map[string][]string) Result {
		r := rec("POST", path, body)
		r.Host, r.ResponseHeaders = "c.example.test", respHeaders
		return e.Evaluate(r, Declarations{Arrangement: map[string]string{"c.example.test": arr}})
	}
	cases := []struct {
		name, arr string
		hdr       map[string][]string
		verdict   string
		with      string
		without   string
	}{
		{"no response recorded", "no-keep", nil, "ok", "", EngDeclConfirmed},
		{"header absent", "no-keep", map[string][]string{"x-other": {"yes"}}, "ok", "", EngDeclContradicted},
		{"confirmed", "no-keep", map[string][]string{"x-kept": {"no"}}, "ok", EngDeclConfirmed, EngDeclContradicted},
		{"confirmed, padded and upper case", "keeps", map[string][]string{"x-kept": {" YES "}}, "ok", EngDeclConfirmed, EngDeclContradicted},
		{"contradicted", "no-keep", map[string][]string{"x-kept": {"yes"}}, "unknown", EngDeclContradicted, EngDeclConfirmed},
		{"says both", "no-keep", map[string][]string{"x-kept": {"no", "yes"}}, "unknown", EngDeclContradicted, EngDeclConfirmed},
		{"unlisted value", "no-keep", map[string][]string{"x-kept": {secret}}, "unknown", EngSignalValue, EngDeclConfirmed},
	}
	for _, c := range cases {
		res := judge("/strict", `{"model":"m-1"}`, c.arr, c.hdr)
		if res.Verdict != c.verdict || (c.with != "" && !has(res, c.with)) || has(res, c.without) {
			t.Errorf("%s: %+v", c.name, res)
		}
		if js, _ := json.Marshal(res); strings.Contains(string(js), secret) {
			t.Errorf("%s: a response header value reached the result", c.name)
		}
	}
	// A contradiction names the reported arrangement in the pack's own word, and cites the pack's source.
	res := judge("/strict", `{"model":"m-1"}`, "no-keep", map[string][]string{"x-kept": {"yes"}})
	for _, f := range res.Findings {
		if f.ID == EngDeclContradicted && (f.Where != "the response reports: keeps" || f.Section != "header") {
			t.Errorf("contradiction finding: %+v", f)
		}
	}

	// Unlisted fields: noted where the provider accepts them, unknown elsewhere.
	if res := judge("/loose", `{"model":"m-1","`+secret+`":1}`, "no-keep", nil); res.Verdict != "ok" || !has(res, EngUnlistedField) || has(res, EngField) {
		t.Errorf("loose endpoint: %+v", res)
	}
	if res := judge("/strict", `{"model":"m-1","extra":1}`, "no-keep", nil); res.Verdict != "unknown" || !has(res, EngField) || has(res, EngUnlistedField) {
		t.Errorf("strict endpoint: %+v", res)
	}
	many := `{"model":"m-1"`
	for i := 0; i < 3*maxFindingsPerKind; i++ {
		many += `,"f` + strconv.Itoa(i) + `":1`
	}
	if res := judge("/loose", many+"}", "no-keep", nil); len(res.Findings) > maxFindingsPerKind+2 {
		t.Errorf("unlisted-field notes are not capped: %d findings", len(res.Findings))
	}

	// A padded model name: accepted only where the pack says the provider trims it.
	if res := judge("/loose", `{"model":" m-1\t"}`, "no-keep", nil); res.Verdict != "ok" || res.Model != "m-1" {
		t.Errorf("padded model on a trimming endpoint: %+v", res)
	}
	if res := judge("/strict", `{"model":" m-1"}`, "no-keep", nil); res.Verdict != "unknown" || !has(res, EngModel) {
		t.Errorf("padded model on an exact endpoint: %+v", res)
	}
	if res := judge("/loose", `{"model":"m -1"}`, "no-keep", nil); !has(res, EngModel) {
		t.Errorf("white space inside a name is not padding: %+v", res)
	}

	for name, broken := range map[string]string{
		"a header value naming no arrangement": strings.Replace(packC, `"yes": "keeps"`, `"yes": "elsewhere"`, 1),
		"an upper-case header name":            strings.Replace(packC, `"name": "x-kept"`, `"name": "X-Kept"`, 1),
		"an upper-case header value":           strings.Replace(packC, `{"no": "no-keep"`, `{"No": "no-keep"`, 1),
		"a header with no source":              strings.Replace(packC, `"section": "header"`, `"section": ""`, 1),
		"an unknown unlisted_fields setting":   strings.Replace(packC, `"unlisted_fields": "accepted"`, `"unlisted_fields": "ignored"`, 1),
	} {
		if broken == packC {
			t.Fatalf("%s: the fixture was not changed", name)
		}
		if _, err := LoadPack([]byte(broken)); err == nil {
			t.Errorf("a pack with %s must not load", name)
		}
	}
}

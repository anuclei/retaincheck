package main

// Every fixture in this file is synthetic.

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/anuclei/retaincheck/internal/engine"
)

// gline is a chat request to the host whose pack names a response header
// that reports the arrangement. tail is extra envelope JSON, such as the
// recorded response headers.
func gline(body, tail string) string {
	return `{"method":"POST","url":"https://` + hostG + `/v1/chat/completions","headers":{},"status":200,"body":{"model":"synthetic-model","messages":[]` + body + `}` + tail + "}\n"
}

func gscan(t *testing.T, content, arr string, extra ...string) (int, string, engine.Report) {
	t.Helper()
	p := write(t, "synthetic.jsonl", content)
	args := append([]string{"scan", p, "--declare", hostG + "=" + arr}, extra...)
	code, out, _ := cli(args...)
	_, js, errOut := cli(append(args, "--json")...)
	var rep engine.Report
	if err := json.Unmarshal([]byte(js), &rep); err != nil {
		t.Fatalf("report is not JSON: %v\n%s%s", err, js, errOut)
	}
	return code, out, rep
}

// The provider's own response says which arrangement applied. A declaration
// it agrees with is confirmed; one it disagrees with cannot stand.
func TestResponseHeaderChecksTheDeclaration(t *testing.T) {
	forms := map[string]string{
		"object":         `,"response_headers":{"X-Zero-Data-Retention":"false"}`,
		"list":           `,"response_headers":[{"name":"x-zero-data-retention","value":" FALSE "}]`,
		"under response": `,"response":{"headers":[{"name":"x-zero-data-retention","value":"false"}]}`,
	}
	for name, tail := range forms {
		code, out, rep := gscan(t, gline("", tail), "standard")
		if code != 0 || rep.Results[0].Verdict != "ok" || !ids(rep.Results[0])[engine.EngDeclConfirmed] {
			t.Errorf("%s: a confirmed declaration must stay ok: exit %d %+v", name, code, rep.Results[0])
		}
		if !strings.Contains(out, "NOTE    "+engine.EngDeclConfirmed) {
			t.Errorf("%s: the report must say the declaration was confirmed:\n%s", name, out)
		}
		code, out, rep = gscan(t, gline("", tail), "zdr")
		if code != 3 || rep.Results[0].Verdict != "unknown" || !ids(rep.Results[0])[engine.EngDeclContradicted] || ids(rep.Results[0])[engine.EngDeclConfirmed] {
			t.Errorf("%s: a contradicted declaration must not pass: exit %d %+v", name, code, rep.Results[0])
		}
		if !strings.Contains(flat(out), "where: the response reports: standard") {
			t.Errorf("%s: the report must name the arrangement the provider reports:\n%s", name, out)
		}
	}
	// The other way round, and a response that says both.
	if _, _, rep := gscan(t, gline("", `,"response_headers":{"x-zero-data-retention":"true"}`), "standard"); !ids(rep.Results[0])[engine.EngDeclContradicted] {
		t.Errorf("true under a standard declaration: %+v", rep.Results[0])
	}
	if _, _, rep := gscan(t, gline("", `,"response_headers":{"x-zero-data-retention":"true"}`), "zdr"); rep.Results[0].Verdict != "ok" || !ids(rep.Results[0])[engine.EngDeclConfirmed] {
		t.Errorf("true under a zdr declaration: %+v", rep.Results[0])
	}
	if _, _, rep := gscan(t, gline("", `,"response_headers":{"x-zero-data-retention":["false","true"]}`), "standard"); rep.Results[0].Verdict != "unknown" || ids(rep.Results[0])[engine.EngDeclConfirmed] {
		t.Errorf("a response reporting both: %+v", rep.Results[0])
	}
	// No response headers, or none that matter: nothing is claimed either way.
	for _, tail := range []string{"", `,"response_headers":{}`, `,"response_headers":{"x-other":"false"}`, `,"response_headers":null`} {
		_, _, rep := gscan(t, gline("", tail), "zdr")
		if rep.Results[0].Verdict != "ok" || ids(rep.Results[0])[engine.EngDeclContradicted] || ids(rep.Results[0])[engine.EngDeclConfirmed] {
			t.Errorf("%q: with no report from the provider the declaration stands: %+v", tail, rep.Results[0])
		}
	}
	// A value the pack does not list is not guessed at, and is never printed.
	code, out, rep := gscan(t, gline("", `,"response_headers":{"x-zero-data-retention":"`+marker+`","`+marker+`":"`+marker+`"}`), "standard")
	if code != 3 || !ids(rep.Results[0])[engine.EngSignalValue] {
		t.Errorf("an unlisted header value: exit %d %+v", code, rep.Results[0])
	}
	_, js, errOut := cli("scan", write(t, "m.jsonl", gline("", `,"response_headers":{"x-zero-data-retention":"`+marker+`"}`)), "--declare", hostG+"=standard", "--json")
	if strings.Contains(strings.ToLower(out+js+errOut), strings.ToLower(marker)) {
		t.Errorf("a response header value reached the output")
	}
	// Response headers of the wrong type are a damaged recording.
	if _, _, rep := gscan(t, gline("", `,"response_headers":"false"`), "standard"); !ids(rep.Results[0])[engine.InBadEnvelope] {
		t.Errorf("malformed response headers: %+v", rep.Results[0])
	}
	// A host whose pack names no such header ignores it.
	line := `{"method":"POST","url":"https://` + hostO + `/v1/embeddings","headers":{},"response_headers":{"x-zero-data-retention":"true"}}` + "\n"
	if _, rep := jsonReport(t, line); ids(rep.Results[0])[engine.EngDeclContradicted] || ids(rep.Results[0])[engine.EngDeclConfirmed] || rep.Results[0].Verdict != "ok" {
		t.Errorf("another provider's header must mean nothing here: %+v", rep.Results[0])
	}
}

// A HAR file carries the response headers, so the check needs nothing extra.
func TestResponseHeaderIsReadFromHAR(t *testing.T) {
	har := `{"log":{"entries":[{"request":{"method":"POST","url":"https://` + hostG + `/v1/chat/completions","headers":[],
	  "postData":{"text":"{\"model\":\"synthetic-model\",\"messages\":[]}"}},
	  "response":{"status":200,"headers":[{"name":"X-Zero-Data-Retention","value":"false"},{"name":"set-cookie","value":"` + marker + `"}]}}]}}`
	p := write(t, "capture.har", har)
	code, out, errOut := cli("scan", p, "--declare", hostG+"=zdr")
	if code != 3 || !strings.Contains(out, "UNKNOWN "+engine.EngDeclContradicted+" — 1 request, entry 1") {
		t.Errorf("exit %d\n%s%s", code, out, errOut)
	}
	if code, out, _ := cli("scan", p, "--standard"); code != 0 || !strings.Contains(out, engine.EngDeclConfirmed) {
		t.Errorf("--standard: exit %d\n%s", code, out)
	}
	if strings.Contains(out+errOut, marker) {
		t.Errorf("a response header reached the output")
	}
}

// Where the provider is known to accept any field name, an unlisted one is
// noted and the request is still judged. Elsewhere it stays unknown.
func TestUnlistedFieldWhereTheProviderAcceptsThem(t *testing.T) {
	code, out, rep := gscan(t, gline(`,"`+marker+`":1,"synthetic_field":2`, ""), "standard")
	if code != 0 || rep.Results[0].Verdict != "ok" || !ids(rep.Results[0])[engine.EngUnlistedField] || ids(rep.Results[0])[engine.EngField] {
		t.Errorf("exit %d %+v", code, rep.Results[0])
	}
	if !strings.Contains(flat(out), "where: body field 3; body field 4") || strings.Contains(out, marker) {
		t.Errorf("the note must say where, by position only:\n%s", out)
	}
	resp := `{"method":"POST","url":"https://` + hostG + `/v1/responses","headers":{},"body":{"model":"synthetic-model","input":"synthetic","store":false,"synthetic_field":1}}` + "\n"
	if code, _, rep := gscan(t, resp, "standard"); code != 3 || !ids(rep.Results[0])[engine.EngField] {
		t.Errorf("an endpoint not seen to accept unlisted fields must stay strict: exit %d %+v", code, rep.Results[0])
	}
	if _, rep := jsonReport(t, chat(`"synthetic_field":1`)); !ids(rep.Results[0])[engine.EngField] {
		t.Errorf("another provider must stay strict: %+v", rep.Results[0])
	}
}

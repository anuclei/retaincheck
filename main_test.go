package main

// Every fixture in this file is synthetic: written by hand for these tests,
// never captured from a real API call or a real customer.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/anuclei/retaincheck/internal/engine"
)

func write(t *testing.T, name, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func cli(args ...string) (int, string, string) {
	var out, errb bytes.Buffer
	code := run(args, strings.NewReader(""), &out, &errb)
	return code, out.String(), errb.String()
}

var declBoth = []string{"--declare", hostA + "=legacy-zdr", "--declare", hostO + "=zdr"}

// scan declares the ZDR arrangement for both hosts. Unless a test sets it
// itself, the workspace is declared to keep Legacy ZDR, since without that
// fact nothing under that arrangement is judged.
func scan(t *testing.T, content string, extra ...string) (int, string, string) {
	t.Helper()
	args := append([]string{"scan", write(t, "synthetic.jsonl", content)}, declBoth...)
	if !strings.Contains(strings.Join(extra, " "), "workspace-retention") {
		args = append(args, "--fact", hostA+":workspace-retention=zdr")
	}
	return cli(append(args, extra...)...)
}

// flat joins a report's wrapped lines, so a test can look for a sentence
// without knowing where the line breaks fall.
func flat(s string) string { return strings.Join(strings.Fields(s), " ") }

// pack returns a built-in pack, so tests read dates and counts from the
// rules instead of repeating them and breaking at the next re-check.
func pack(t *testing.T, id string) *engine.Pack {
	t.Helper()
	for _, p := range builtin(t).Packs() {
		if p.ID == id {
			return p
		}
	}
	t.Fatalf("no pack %s", id)
	return nil
}

func checkedDate(t *testing.T, id string) time.Time {
	t.Helper()
	d, err := time.Parse(engine.DateLayout, pack(t, id).Checked)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func jsonReport(t *testing.T, content string, extra ...string) (int, engine.Report) {
	t.Helper()
	code, out, errOut := scan(t, content, append(extra, "--json")...)
	var rep engine.Report
	if err := json.Unmarshal([]byte(out), &rep); err != nil {
		t.Fatalf("report is not JSON: %v\nstdout: %s\nstderr: %s", err, out, errOut)
	}
	return code, rep
}

func ids(res engine.Result) map[string]bool {
	m := map[string]bool{}
	for _, f := range res.Findings {
		m[f.ID] = true
	}
	return m
}

func TestExitCodes(t *testing.T) {
	ok := msg("claude-sonnet-5-6", "") + "\n"
	outside := env("POST", "https://"+hostA+"/v1/files", "") + "\n"
	blockedLine := msg("claude-opus-5-6", "") + "\n"
	unknownLine := msg("claude-synthetic", "") + "\n"

	if code, out, _ := scan(t, ok+ok); code != 0 || !strings.Contains(out, "RESULT: ok") {
		t.Errorf("all ok: exit %d\n%s", code, out)
	}
	if code, out, _ := scan(t, ok+outside); code != 1 || !strings.Contains(out, "RESULT: FOUND") {
		t.Errorf("outside: exit %d\n%s", code, out)
	}
	code, out, _ := scan(t, ok+blockedLine, "--fact", hostA+":workspace-retention=zdr", "--fact", hostA+":covered-model-access=none")
	if code != 1 || !strings.Contains(out, "BLOCKED anthropic.zdr.opus-5-6-not-eligible") {
		t.Errorf("blocked: exit %d\n%s", code, out)
	}
	// "Cannot tell" is its own exit code, and never passes.
	if code, out, _ := scan(t, ok+unknownLine); code != 3 || !strings.Contains(out, "RESULT: CANNOT TELL") {
		t.Errorf("unknown: exit %d\n%s", code, out)
	}
	// Found something wins over cannot tell, and the report still shows both.
	if code, out, _ := scan(t, outside+unknownLine); code != 1 || !strings.Contains(out, "outside 1, blocked 0, unknown 1") {
		t.Errorf("mixed: exit %d\n%s", code, out)
	}
	if code, _, errOut := cli("scan", filepath.Join(t.TempDir(), "absent.jsonl")); code != 2 || !strings.Contains(errOut, "cannot open") {
		t.Errorf("missing file: exit %d %q", code, errOut)
	}
	if code, _, _ := cli("probe", "x"); code != 2 {
		t.Errorf("unknown command: exit %d", code)
	}
}

// Checking nothing is not the same as finding nothing.
func TestEmptyInputNeverPasses(t *testing.T) {
	for _, content := range []string{"", "\n\n  \n"} {
		code, out, _ := scan(t, content)
		if code != 3 || !strings.Contains(out, "NOTHING TO CHECK") {
			t.Errorf("empty input %q: exit %d\n%s", content, code, out)
		}
		if strings.Contains(out, "RESULT: ok") {
			t.Errorf("empty input reported ok")
		}
	}
}

// The arrangement is declared, never inferred.
func TestNoDeclarationIsUnknown(t *testing.T) {
	p := write(t, "synthetic.jsonl", msg("claude-sonnet-5-6", "")+"\n")
	code, out, _ := cli("scan", p)
	if code != 3 || !strings.Contains(out, engine.EngNoDeclaration) {
		t.Errorf("exit %d\n%s", code, out)
	}
	// A declaration for one host says nothing about another.
	code, out, _ = cli("scan", p, "--declare", hostO+"=zdr")
	if code != 3 || !strings.Contains(out, engine.EngNoDeclaration) {
		t.Errorf("exit %d\n%s", code, out)
	}
}

func TestBadDeclarationsStopTheRun(t *testing.T) {
	p := write(t, "synthetic.jsonl", msg("claude-sonnet-5-6", "")+"\n")
	for _, args := range [][]string{
		{"--declare", hostA + "=zdr"},          // another provider's name for it
		{"--declare", hostA},                   // no arrangement
		{"--declare", "synthetic.invalid=zdr"}, // no pack for the host
		{"--declare", hostA + "=legacy-zdr", "--fact", hostA + ":workspace-retention=maybe"},
		{"--declare", hostA + "=legacy-zdr", "--fact", hostO + ":workspace-retention=zdr"},
		{"--url", "not-a-url"},
	} {
		if code, _, _ := cli(append([]string{"scan", p}, args...)...); code != 2 {
			t.Errorf("%v: want exit 2, got %d", args, code)
		}
	}
}

// "ZDR" does not mean the same thing at two providers, and the same action
// is judged by each host's own rules.
func TestSameActionUnderBothPacks(t *testing.T) {
	lines := env("POST", "https://"+hostA+"/v1/messages/batches", "") + "\n" +
		env("POST", "https://"+hostO+"/v1/batches", "") + "\n" +
		msg("claude-sonnet-5-6", `"store":true`) + "\n" +
		chat(`"store":true`) + "\n"
	code, rep := jsonReport(t, lines)
	if code != 1 || len(rep.Results) != 4 {
		t.Fatalf("exit %d, %d results", code, len(rep.Results))
	}
	if !ids(rep.Results[0])["anthropic.zdr.message-batches"] || rep.Results[0].Pack != "anthropic-api" {
		t.Errorf("batch on the first host: %+v", rep.Results[0])
	}
	if !ids(rep.Results[1])["openai.zdr.batches"] || rep.Results[1].Pack != "openai-api" {
		t.Errorf("batch on the second host: %+v", rep.Results[1])
	}
	// store is a field one API defines and the other does not.
	if rep.Results[2].Verdict != "unknown" || !ids(rep.Results[2])[engine.EngField] {
		t.Errorf("store sent to a host that does not define it: %+v", rep.Results[2])
	}
	if rep.Results[3].Verdict != "ok" || !ids(rep.Results[3])["openai.zdr.store-forced-false"] {
		t.Errorf("store sent to the host that overrides it: %+v", rep.Results[3])
	}
}

// Many hosts accept requests shaped like another provider's. The host
// decides, never the body shape or the model name.
func TestProviderShapedRequestToUnknownHost(t *testing.T) {
	lines := env("POST", "https://gateway.synthetic.invalid/v1/chat/completions", `{"model":"claude-sonnet-5-6","messages":[]}`) + "\n" +
		env("POST", "http://localhost:11434/v1/messages", `{"model":"claude-sonnet-5-6","max_tokens":1,"messages":[]}`) + "\n" +
		env("POST", "https://"+hostA+".synthetic.invalid/v1/messages", `{"model":"claude-sonnet-5-6","max_tokens":1,"messages":[]}`) + "\n"
	code, rep := jsonReport(t, lines)
	if code != 3 {
		t.Fatalf("exit %d", code)
	}
	for _, res := range rep.Results {
		if res.Verdict != "unknown" || !ids(res)[engine.EngNoPack] || res.Host != "" || res.Model != "" {
			t.Errorf("line %d: %+v", res.Line, res)
		}
	}
	_, out, _ := scan(t, lines)
	if !strings.Contains(out, "gateway or proxy") || !strings.Contains(out, "upstream") {
		t.Errorf("the report must say the upstream host's terms may also apply:\n%s", out)
	}
}

// A body alone must never be ok by assuming where it was sent.
func TestBareBodyNeverPasses(t *testing.T) {
	body := `{"model":"claude-sonnet-5-6","max_tokens":16,"messages":[{"role":"user","content":"synthetic"}]}` + "\n"
	code, rep := jsonReport(t, body)
	if code != 3 || rep.Results[0].Verdict != "unknown" || !ids(rep.Results[0])[engine.InNoURL] {
		t.Fatalf("exit %d: %+v", code, rep.Results)
	}
	// With --url the user says where it went. Headers still were not
	// recorded, so it is counted as "ok apart from headers" and does not pass.
	code, rep = jsonReport(t, body, "--url", "https://"+hostA+"/v1/messages")
	res := rep.Results[0]
	if code != 3 || res.Verdict != "unknown" || !res.OKApartFromHeaders || rep.OKApartFromHeaders != 1 || !ids(res)[engine.EngHeadersMissing] {
		t.Fatalf("exit %d: %+v", code, res)
	}
	// The same body is also a well-formed request to the other host's API,
	// which is why its shape can never be used to guess where it went.
	code, rep = jsonReport(t, body, "--url", "https://"+hostO+"/v1/chat/completions")
	if code != 3 || rep.Results[0].Pack != "openai-api" || rep.Results[0].Verdict != "unknown" || !rep.Results[0].OKApartFromHeaders {
		t.Fatalf("exit %d: %+v", code, rep.Results[0])
	}
}

func TestHeaders(t *testing.T) {
	body := `{"model":"claude-sonnet-5-6","max_tokens":16,"messages":[]}`
	u := "https://" + hostA + "/v1/messages"
	lines := `{"method":"POST","url":"` + u + `","headers":{"Anthropic-Beta":"context-management-2025-06-27, fast-mode-2026-02-01"},"body":` + body + "}\n" +
		`{"method":"POST","url":"` + u + `","headers":{"anthropic-beta":"synthetic-beta-2099-01-01"},"body":` + body + "}\n" +
		`{"method":"POST","url":"` + u + `","headers":[{"name":"anthropic-beta","value":"fast-mode-2026-02-01"},{"name":"ANTHROPIC-BETA","value":"synthetic-beta-2099-01-01"}],"body":` + body + "}\n" +
		`{"method":"POST","url":"` + u + `","body":` + body + "}\n" +
		`{"method":"POST","url":"` + u + `","headers":"synthetic","body":` + body + "}\n"
	_, rep := jsonReport(t, lines)
	want := []struct {
		verdict, id string
	}{{"ok", ""}, {"unknown", engine.EngHeaderToken}, {"unknown", engine.EngHeaderToken}, {"unknown", engine.EngHeadersMissing}, {"unknown", engine.InBadEnvelope}}
	for i, w := range want {
		res := rep.Results[i]
		if res.Verdict != w.verdict || (w.id != "" && !ids(res)[w.id]) {
			t.Errorf("line %d: want %s %s, got %+v", i+1, w.verdict, w.id, res)
		}
	}
	if rep.Results[2].Findings[0].Where != "header anthropic-beta, token 2" {
		t.Errorf("an unlisted token is described by position, got %q", rep.Results[2].Findings[0].Where)
	}
}

func TestDamagedAndOddLines(t *testing.T) {
	ok := msg("claude-sonnet-5-6", "")
	big := msg("claude-sonnet-5-6", `"system":"`+strings.Repeat("s", 5000)+`"`)
	lines := strings.Join([]string{
		ok,
		ok[:len(ok)/2], // truncated JSON
		`[1,2,3]`,      // not an object
		ok + ok,        // two values on one line
		big,            // over the limit set below
		msg("claude-sonnet-5-6", `"max_tokens":99`), // a duplicate key in the body
		`{"method":"POST","url":"https://` + hostA + `/v1/messages","url":"https://` + hostO + `/v1/chat/completions","headers":{},"body":{}}`,
		`{"method":"POST","url":"/v1/messages","headers":{},"body":{}}`,
		`{"url":"https://` + hostA + `/v1/messages","headers":{},"body":{}}`,
		`{"method":"POST","url":"https://` + hostA + `/v1/messages","headers":{},"body":"not json"}`,
		`{"method":"POST","url":"https://` + hostA + `/v1/messages","headers":{}}`,
		`{"method":"POST","url":"https://` + hostA + `/v1/messages","headers":{},"body":"{\"model\":\"claude-sonnet-5-6\",\"max_tokens\":1,\"messages\":[]}"}`,
		"",
		ok,
	}, "\n") // no trailing newline
	code, rep := jsonReport(t, "\xef\xbb\xbf"+lines, "--max-line-bytes", "2000")
	want := []struct {
		line          int
		verdict, need string
	}{
		{1, "ok", ""},
		{2, "unknown", engine.InUnparseable},
		{3, "unknown", engine.InUnparseable},
		{4, "unknown", engine.InUnparseable},
		{5, "unknown", engine.InOversized},
		{6, "unknown", engine.InDuplicateKey},
		{7, "unknown", engine.InDuplicateKey},
		{8, "unknown", engine.InBadURL},
		{9, "unknown", engine.InNoMethod},
		{10, "unknown", engine.EngBodyNotJSON},
		{11, "unknown", engine.EngBodyMissing},
		{12, "ok", ""}, // a body stored as a string, as HAR does
		{14, "ok", ""}, // the blank line is skipped but still counted
	}
	if code != 3 || len(rep.Results) != len(want) {
		t.Fatalf("exit %d, %d results, want %d", code, len(rep.Results), len(want))
	}
	for i, w := range want {
		res := rep.Results[i]
		if res.Line != w.line || res.Verdict != w.verdict || (w.need != "" && !ids(res)[w.need]) {
			t.Errorf("want line %d %s %s, got %+v", w.line, w.verdict, w.need, res)
		}
	}
	// The scan carries on past an oversized line with the default limit too.
	huge := msg("claude-sonnet-5-6", `"system":"`+strings.Repeat("s", 17<<20)+`"`)
	code, rep = jsonReport(t, ok+"\n"+huge+"\n"+ok+"\n")
	if code != 3 || len(rep.Results) != 3 || !ids(rep.Results[1])[engine.InOversized] || rep.Results[2].Verdict != "ok" {
		t.Errorf("17 MiB line: exit %d, %d results", code, len(rep.Results))
	}
}

// Every finding is reported, not just the first.
func TestEveryFindingIsReported(t *testing.T) {
	line := msg("claude-sonnet-5-6", `"synthetic_one":1,"mcp_servers":[{"name":"s"}],"thread":{"id":"s"},`+
		`"tools":[{"type":"code_execution_20260120","name":"code_execution"},{"type":"web_search_20260318","name":"web_search"},{"type":"synthetic_tool"}]`)
	_, rep := jsonReport(t, line+"\n")
	got := ids(rep.Results[0])
	for _, id := range []string{"anthropic.zdr.messages", "anthropic.zdr.code-execution", "anthropic.zdr.mcp-connector",
		"anthropic.zdr.web-dynamic-filtering", "anthropic.zdr.message-threads", engine.EngField, engine.EngValue} {
		if !got[id] {
			t.Errorf("missing %s in %v", id, got)
		}
	}
	if rep.Results[0].Verdict != "outside" {
		t.Errorf("verdict %s", rep.Results[0].Verdict)
	}
}

func TestMixedHostsAndVerdicts(t *testing.T) {
	lines := strings.Join([]string{
		msg("claude-sonnet-5-6", ""),
		chat(""),
		env("POST", "https://"+hostO+"/v1/vector_stores", ""),
		msg("claude-fable-5-2", ""),
		env("POST", "https://synthetic.invalid/v1/chat/completions", `{}`),
		resp(`"store":true`),
	}, "\n") + "\n"
	code, out, _ := scan(t, lines, "--fact", hostA+":workspace-retention=zdr", "--fact", hostA+":covered-model-access=none")
	for _, want := range []string{"6 requests read", "RESULT: FOUND", "ok 3, outside 1, blocked 1, unknown 1",
		hostA + " (pack anthropic-api", hostO + " (pack openai-api", "declared legacy-zdr", "declared zdr",
		"BLOCKED anthropic.zdr.fable-mythos-not-authorized — 1 request, line 4",
		"OUTSIDE openai.zdr.vector-stores — 1 request, line 3",
		"NOTE    openai.zdr.store-forced-false — 1 request, line 6",
		"requests with no recognized host", "provider: refuses the request", "provider: accepts the request but silently changes it"} {
		if !strings.Contains(out, want) {
			t.Errorf("report lacks %q", want)
		}
	}
	if code != 1 {
		t.Errorf("exit %d\n%s", code, out)
	}
}

const marker = "ZQXMARKER91c7"

// Plant a marker everywhere input content can sit, and prove it reaches
// neither stdout nor stderr, in text or JSON.
func TestNothingFromTheInputIsPrinted(t *testing.T) {
	m := marker
	u := "https://" + hostA
	lines := []string{
		// content fields, an unlisted field name, model and tool type
		`{"method":"POST","url":"` + u + `/v1/messages?key=` + m + `&x=` + m + `#` + m + `","headers":{"x-api-key":"` + m + `","authorization":"Bearer ` + m + `","anthropic-beta":"` + m + `,` + m + `-2","` + m + `":"` + m + `"},` +
			`"body":{"model":"` + m + `","max_tokens":1,"system":"` + m + `","metadata":{"user_id":"` + m + `"},"` + m + `":"` + m + `",` +
			`"messages":[{"role":"user","content":"` + m + `"}],"tools":[{"type":"` + m + `","name":"` + m + `"},{"name":"` + m + `","description":"` + m + `","input_schema":{"` + m + `":1}},"` + m + `"],` +
			`"mcp_servers":[{"url":"https://` + m + `.invalid","authorization_token":"` + m + `"}],"thread":{"id":"` + m + `"}}}`,
		// credentials in the URL, the marker as host, path, method and envelope key
		`{"method":"POST","url":"https://` + m + `:` + m + `@` + hostA + `/v1/files/` + m + `?` + m + `","headers":{}}`,
		`{"method":"` + m + `","url":"https://` + m + `.invalid/` + m + `","headers":{},"body":{"model":"` + m + `"}}`,
		`{"method":"POST","url":"https://` + hostA + `/v1/` + m + `","headers":{},"` + m + `":"` + m + `"}`,
		`{"method":"POST","url":"` + m + `","headers":{}}`,
		`{"method":"POST","url":{"` + m + `":"` + m + `"}}`,
		`{"method":"POST","url":"` + u + `/v1/messages","headers":{"anthropic-beta":{"` + m + `":1}}}`,
		`{"method":"POST","url":"` + u + `/v1/messages","headers":{},"body":"` + m + ` not json"}`,
		`{"method":"POST","url":"` + u + `/v1/messages","headers":{},"body":"{\"model\":\"` + m + `\",\"` + m + `\":1}"}`,
		// the other host
		`{"method":"POST","url":"https://` + hostO + `/v1/responses?` + m + `","headers":{"OpenAI-Beta":"` + m + `=v9","OpenAI-Project":"` + m + `"},"body":{"model":"` + m + `","input":"` + m + `","conversation":"` + m + `","previous_response_id":"` + m + `","` + m + `":true,"tools":[{"type":"` + m + `"}]}}`,
		// malformed, truncated, wrong type, duplicate keys, control characters, invalid UTF-8
		`{"method":"POST","url":"` + u + `/v1/messages","body":{"model":"` + m,
		m + ` this is not JSON ` + m,
		`"` + m + `"`,
		`{"` + m + `":1,"` + m + `":2}`,
		`{"method":"POST","url":"` + u + `/v1/messages","headers":{},"body":{"model":"` + m + `","model":"` + m + `2"}}`,
		"{\"method\":\"POST\",\"url\":\"" + u + "/v1/messages\",\"body\":\"\x1b[2J" + m + "\"}",
		"{\"" + m + "\xff\xfe\": \"" + m + "\"}",
		// far over the line limit used below
		`{"method":"POST","url":"` + u + `/v1/messages","body":{"system":"` + strings.Repeat(m, 400) + `"}}`,
	}
	content := strings.Join(lines, "\n") + "\n" + m // and an unterminated last line
	runs := [][]string{
		{},
		{"--json"},
		{"--max-line-bytes", "3000"},
		{"--max-line-bytes", "40", "--json"},
		{"--url", "https://" + hostA + "/v1/messages"},
		{"--url", "https://" + hostO + "/v1/responses", "--json"},
		{"--fact", hostA + ":workspace-retention=30-day"},
	}
	for _, extra := range runs {
		code, out, errOut := scan(t, content, extra...)
		if code != 1 && code != 3 {
			t.Errorf("%v: exit %d", extra, code)
		}
		for name, text := range map[string]string{"stdout": out, "stderr": errOut} {
			if strings.Contains(strings.ToLower(text), strings.ToLower(m)) {
				i := strings.Index(strings.ToLower(text), strings.ToLower(m))
				lo := i - 200
				if lo < 0 {
					lo = 0
				}
				t.Errorf("%v: the marker reached %s, near: …%s", extra, name, text[lo:i])
			}
			if strings.ContainsRune(text, 0x1b) {
				t.Errorf("%v: a raw escape character reached %s", extra, name)
			}
		}
		if len(out) < 200 {
			t.Errorf("%v: the report is suspiciously short: %q", extra, out)
		}
	}
	// The run must have exercised the lines, not skipped them.
	_, rep := jsonReport(t, content)
	if rep.Requests != len(lines)+1 {
		t.Errorf("read %d requests, want %d", rep.Requests, len(lines)+1)
	}
	if !ids(rep.Results[0])["anthropic.zdr.mcp-connector"] || !ids(rep.Results[1])["anthropic.zdr.files"] {
		t.Errorf("planted lines were not judged: %+v %+v", rep.Results[0], rep.Results[1])
	}
}

func TestStaleRulesWarn(t *testing.T) {
	line := msg("claude-sonnet-5-6", "") + "\n"
	a := pack(t, "anthropic-api")
	checked := checkedDate(t, "anthropic-api")
	defer func() { now = time.Now }()
	now = func() time.Time { return checked.AddDate(0, 0, 1) }
	if code, out, _ := scan(t, line); code != 0 || strings.Contains(out, "warning:") {
		t.Errorf("fresh rules must not warn: exit %d\n%s", code, out)
	}
	now = func() time.Time { return checked.AddDate(0, 0, 60) }
	code, out, _ := scan(t, line)
	want := fmt.Sprintf("warning: pack anthropic-api: %d of %d rules were last checked more than 45 days ago (oldest %s)", len(a.Rules), len(a.Rules), a.Checked)
	if code != 0 || !strings.Contains(flat(out), want) {
		t.Errorf("stale rules must warn without changing the result: exit %d, want %q\n%s", code, want, out)
	}
	if _, out, _ := scan(t, line, "--max-rule-age", "400"); strings.Contains(out, "warning:") {
		t.Errorf("--max-rule-age was not honoured:\n%s", out)
	}
	_, rep := jsonReport(t, line)
	if len(rep.Warnings) != len(builtin(t).Packs()) {
		t.Errorf("JSON report should carry one warning per pack, got %v", rep.Warnings)
	}
}

func TestFlagsInAnyOrderAndStdin(t *testing.T) {
	p := write(t, "synthetic.jsonl", msg("claude-sonnet-5-6", "")+"\n")
	for _, args := range [][]string{
		{"scan", p, "--declare", hostA + "=standard"},
		{"scan", "--declare", hostA + "=standard", p},
	} {
		if code, out, _ := cli(args...); code != 0 {
			t.Errorf("%v: exit %d\n%s", args[1:], code, out)
		}
	}
	if code, _, errOut := cli("scan", p, "second.jsonl"); code != 2 || !strings.Contains(errOut, "unexpected argument") {
		t.Errorf("a second file must be rejected: exit %d %q", code, errOut)
	}
	var out, errb bytes.Buffer
	code := run([]string{"scan", "-", "--declare", hostA + "=standard"}, strings.NewReader(msg("claude-sonnet-5-6", "")+"\n"), &out, &errb)
	if code != 0 || !strings.Contains(out.String(), "standard input: 1 request read") {
		t.Errorf("stdin: exit %d\n%s", code, out.String())
	}
}

func TestUsageListsCoverageFromPacks(t *testing.T) {
	code, _, errOut := cli()
	if !strings.Contains(errOut, "what each provider keeps") {
		t.Errorf("usage should open by saying what the tool is for:\n%.300s", errOut)
	}
	for _, want := range []string{hostA, hostO, "--declare " + hostA + "=legacy-zdr", "--declare " + hostO + "=zdr",
		"--declare " + hostA + "=standard", "--declare " + hostO + "=standard",
		"--fact " + hostA + ":workspace-retention=30-day|zdr", "rules checked " + pack(t, "anthropic-api").Checked} {
		if !strings.Contains(errOut, want) {
			t.Errorf("usage lacks %q", want)
		}
	}
	if code != 2 {
		t.Errorf("exit %d", code)
	}
}

func TestInputIsNotModified(t *testing.T) {
	content := msg("claude-sonnet-5-6", "") + "\n"
	p := write(t, "synthetic.jsonl", content)
	if err := os.Chmod(p, 0o444); err != nil {
		t.Fatal(err)
	}
	before, _ := os.Stat(p)
	if code, _, _ := cli("scan", p, "--declare", hostA+"=standard"); code != 0 {
		t.Fatalf("a read-only file must be scannable, exit %d", code)
	}
	after, _ := os.Stat(p)
	got, _ := os.ReadFile(p)
	if string(got) != content || !after.ModTime().Equal(before.ModTime()) {
		t.Fatal("the input file changed")
	}
	entries, _ := os.ReadDir(filepath.Dir(p))
	if len(entries) != 1 {
		t.Fatalf("the scan left files behind: %v", entries)
	}
}

func goSources(t *testing.T) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.Walk(".", func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if !info.IsDir() && strings.HasSuffix(path, ".go") && !strings.HasSuffix(path, "_test.go") {
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			out[path] = string(data)
		}
		return nil
	})
	if err != nil || len(out) < 6 {
		t.Fatalf("found %d source files, err %v", len(out), err)
	}
	return out
}

// Provider names belong in pack data. None may appear in Go code.
func TestNoProviderNamesInCode(t *testing.T) {
	names := regexp.MustCompile(`(?i)anthropic|openai|claude|chatgpt|gpt-|gemini|vertex|bedrock|xai\b|grok|mistral|cohere`)
	for path, src := range goSources(t) {
		if loc := names.FindStringIndex(src); loc != nil {
			t.Errorf("%s names a provider: %q", path, src[loc[0]:loc[1]])
		}
	}
}

// No network, no subprocesses, and nothing that writes a file.
func TestCodeCannotCallOutOrWrite(t *testing.T) {
	banned := regexp.MustCompile(`"net/http[^"]*"|"net"|"net/rpc"|"os/exec"|"syscall"|"plugin"|os\.(Create|OpenFile|WriteFile|Remove|Rename|Mkdir)|ioutil\.WriteFile`)
	for path, src := range goSources(t) {
		if loc := banned.FindStringIndex(src); loc != nil {
			t.Errorf("%s uses %s", path, src[loc[0]:loc[1]])
		}
	}
	// The marker test captures the writers handed to run. Code that wrote to
	// the process's own streams would get past it, so nothing below main may
	// reach for them.
	direct := regexp.MustCompile(`os\.Std(out|err)|\bprintln\(|\bprint\(|(?m:^\s*"log(/slog)?"$)|fmt\.Print(f|ln)?\(`)
	for path, src := range goSources(t) {
		if path == "main.go" {
			src = strings.Replace(src, "func main() { os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr)) }", "", 1)
		}
		if loc := direct.FindStringIndex(src); loc != nil {
			t.Errorf("%s writes to a process stream directly: %s", path, src[loc[0]:loc[1]])
		}
	}
	mod, err := os.ReadFile("go.mod")
	if err != nil || strings.Contains(string(mod), "require") {
		t.Errorf("go.mod must have no dependencies (err %v)", err)
	}
}

// Every rule is data with a source, a date and a reason in our own words.
func TestRulesCarryTheirProvenance(t *testing.T) {
	for _, p := range builtin(t).Packs() {
		for _, r := range p.Rules {
			if !strings.HasPrefix(r.Source.URL, "https://") || r.Source.Section == "" || len(r.Reason) < 20 || r.Checked == "" || r.Action == "" {
				t.Errorf("rule %s lacks provenance: %+v", r.ID, r)
			}
			if !strings.HasPrefix(r.ID, strings.SplitN(p.ID, "-", 2)[0]+".") {
				t.Errorf("rule %s is not named for its pack %s", r.ID, p.ID)
			}
		}
	}
}

// Most people have no special agreement. Declared as standard, the report
// says what is kept, for how long, and how to stop it, longest first.
func TestStandardArrangementSaysWhatIsKept(t *testing.T) {
	lines := strings.Join([]string{
		msg("claude-sonnet-5-6", ""),
		msg("claude-sonnet-5-6", ""),
		env("POST", "https://"+hostA+"/v1/files", ""),
		resp(""),
		resp(`"store":false`),
		env("POST", "https://"+hostO+"/v1/moderations", ""),
		env("POST", "https://"+hostO+"/v1/vector_stores", ""),
	}, "\n") + "\n"
	std := []string{"scan", write(t, "synthetic.jsonl", lines), "--declare", hostA + "=standard", "--declare", hostO + "=standard"}
	code, out, _ := cli(std...)
	if code != 1 {
		t.Errorf("files and vector stores outlast the standard period: want exit 1, got %d", code)
	}
	for _, want := range []string{
		"WHAT IS KEPT, according to each provider's documentation",
		"until you delete them or they expire: uploaded files (1 request)",
		"up to 30 days: prompts and outputs (2 requests)",
		"at least 30 days, no upper limit stated: the response and its input, as application state (1 request)",
		`to stop: Set "store": false on the request.`,
		"not kept: nothing, per the page's endpoint table (1 request)",
		"OUTSIDE openai.standard.responses-stored — 1 request, line 4",
		"always: Content that Anthropic's automated trust and safety systems flag can be kept for up to 2 years",
		"always: Data sent to the API is not used to train OpenAI's models unless you opt in.",
		"declared standard",
		"SOURCES", "[1] Standard Retention Timeframe, checked " + pack(t, "anthropic-api").Checked,
		"https://privacy.claude.com/en/articles/7996866-how-long-do-you-store-my-organization-s-data",
	} {
		if !strings.Contains(flat(out), flat(want)) {
			t.Errorf("report lacks %q\n%s", want, out)
		}
	}
	// It fits a terminal: nothing but a bare source link runs past 100 columns.
	for i, l := range strings.Split(out, "\n") {
		if i == 0 {
			continue // the first line names the input file, however long its path
		}
		if len([]rune(l)) > 100 && !strings.HasPrefix(strings.TrimSpace(l), "https://") {
			t.Errorf("line is %d columns wide: %s", len([]rune(l)), l)
		}
	}
	// Each source is listed once, however many rows cite it.
	// Three sections of that page are cited here, by several rows and caveats.
	if n := strings.Count(out, "https://privacy.claude.com/en/articles/7996866"); n != 3 {
		t.Errorf("the retention policy page should appear once per section cited (3), got %d", n)
	}
	// Longest retention comes first within a host.
	if i, j := strings.Index(out, "until you delete them or they expire"), strings.Index(out, "up to 30 days: prompts and outputs"); i < 0 || j < 0 || i > j {
		t.Errorf("open-ended retention must be listed before 30 days")
	}
	var rep engine.Report
	_, js, _ := cli(append(std, "--json")...)
	if err := json.Unmarshal([]byte(js), &rep); err != nil {
		t.Fatal(err)
	}
	if rep.Declared[hostA] != "standard" || len(rep.Always) < 4 {
		t.Errorf("the JSON report must carry what was declared and the standing caveats: %+v %+v", rep.Declared, rep.Always)
	}
	if len(rep.Kept) < 5 || rep.Kept[0].Host != hostA || !rep.Kept[0].OpenEnded || rep.Kept[0].Stop == "" || rep.Kept[0].Source == "" {
		t.Errorf("JSON kept summary: %+v", rep.Kept)
	}
	// The same requests under the other arrangement are judged by other rules.
	_, rep2 := jsonReport(t, lines)
	if ids(rep2.Results[0])["anthropic.standard.messages"] || !ids(rep2.Results[0])["anthropic.zdr.messages"] {
		t.Errorf("an arrangement's rules must not leak into another: %+v", rep2.Results[0])
	}
}

const harFixture = `{"log":{"version":"1.2","creator":{"name":"synthetic"},"entries":[
 {"request":{"method":"POST","url":"https://api.anthropic.com/v1/messages?beta=MARK","headers":[{"name":"x-api-key","value":"MARK"},{"name":"anthropic-version","value":"2023-06-01"}],
   "cookies":[{"name":"MARK","value":"MARK"}],"queryString":[{"name":"beta","value":"MARK"}],
   "postData":{"mimeType":"application/json","text":"{\"model\":\"claude-sonnet-5-6\",\"max_tokens\":8,\"messages\":[{\"role\":\"user\",\"content\":\"MARK\"}]}"}},
  "response":{"status":200,"content":{"text":"MARK"},"headers":[{"name":"MARK","value":"MARK"}]}},
 {"request":{"method":"POST","url":"https://api.anthropic.com/v1/files","headers":[],"postData":{"mimeType":"multipart/form-data","text":"MARK"}},"response":{"status":200}},
 {"request":{"method":"POST","url":"https://api.anthropic.com/v1/messages","headers":[],
   "postData":{"text":"{\"model\":\"claude-opus-5-6\",\"max_tokens\":8,\"messages\":[]}"}},"response":{"status":200}},
 {"request":{"method":"POST","url":"https://MARK.invalid/v1/messages","headers":[],"postData":{"text":"MARK"}},"response":{"status":500}},
 {"MARK":"MARK"}
]}}`

func TestHARFilesAreReadDirectly(t *testing.T) {
	content := strings.ReplaceAll(harFixture, "MARK", marker)
	p := write(t, "capture.HAR", content)
	zdr := []string{"--declare", hostA + "=legacy-zdr", "--fact", hostA + ":workspace-retention=zdr", "--fact", hostA + ":covered-model-access=none"}
	code, out, errOut := cli(append([]string{"scan", p}, zdr...)...)
	if code != 1 {
		t.Fatalf("exit %d\n%s%s", code, out, errOut)
	}
	for _, want := range []string{"5 requests read", "OUTSIDE anthropic.zdr.files — 1 request, entry 2", "UNKNOWN engine.prediction-contradicted — 1 request, entry 3",
		"UNKNOWN input.unparseable — 1 request, entry 5", "UNKNOWN engine.no-pack — 1 request, entry 4"} {
		if !strings.Contains(out, want) {
			t.Errorf("report lacks %q\n%s", want, out)
		}
	}
	// Entry 3: the rules say an undeclared-eligible Opus 5.6 call is refused,
	// and the recording shows it was served. That must not be reported as blocked.
	if strings.Contains(out, "BLOCKED") || !strings.Contains(out, "blocked 0") {
		t.Errorf("a served request must not be called blocked:\n%s", out)
	}
	_, js, _ := cli(append([]string{"scan", p, "--json"}, zdr...)...)
	if strings.Contains(strings.ToLower(out+errOut+js), strings.ToLower(marker)) {
		t.Errorf("the marker leaked from a HAR file")
	}
	// A capture saved under another name is still recognized by how it starts.
	q := write(t, "capture.json", "\n  "+content)
	if code, out, _ := cli(append([]string{"scan", q}, zdr...)...); code != 1 || !strings.Contains(out, "5 requests read") {
		t.Errorf("a HAR file saved as .json: exit %d\n%s", code, out)
	}
	// Forced to the other format, it is a pile of lines that are not requests.
	if code, out, _ := cli(append([]string{"scan", q, "--format", "jsonl"}, zdr...)...); code != 3 || strings.Contains(out, "5 requests read") {
		t.Errorf("--format jsonl on a HAR file: exit %d\n%s", code, out)
	}
	for _, bad := range [][]string{{"scan", write(t, "x.har", msg("claude-sonnet-5-6", "")+"\n")}, {"scan", p, "--url", "https://" + hostA + "/v1/messages"}, {"scan", p, "--format", "xml"}} {
		code, out, errOut := cli(append(bad, zdr...)...)
		if code != 2 || strings.Contains(strings.ToLower(out+errOut), strings.ToLower(marker)) {
			t.Errorf("%v: want exit 2 and no leak, got %d %q", bad[2:], code, errOut)
		}
	}
}

// A recorded status is the provider's own word, so it checks the rules.
func TestRecordedStatusInJSONLines(t *testing.T) {
	body := `{"model":"claude-opus-5-6","max_tokens":8,"messages":[]}`
	line := func(status string) string {
		return `{"method":"POST","url":"https://` + hostA + `/v1/messages","headers":{},"status":` + status + `,"body":` + body + "}\n"
	}
	facts := []string{"--fact", hostA + ":workspace-retention=zdr", "--fact", hostA + ":covered-model-access=none"}
	code, rep := jsonReport(t, line("400")+line("200"), facts...)
	if rep.Results[0].Verdict != "blocked" || !ids(rep.Results[0])[engine.EngRecordedError] {
		t.Errorf("refused as predicted: %+v", rep.Results[0])
	}
	if rep.Results[1].Verdict != "unknown" || !ids(rep.Results[1])[engine.EngContradicted] {
		t.Errorf("served against the prediction: %+v", rep.Results[1])
	}
	if code != 1 {
		t.Errorf("exit %d", code)
	}
}

func TestRulesCommand(t *testing.T) {
	code, out, errOut := cli("rules")
	if code != 0 || errOut != "" {
		t.Fatalf("exit %d %q", code, errOut)
	}
	n := 0
	for _, p := range builtin(t).Packs() {
		for _, r := range p.Rules {
			n++
			if !strings.Contains(out, "| `"+r.ID+"` | "+r.Verdict+" |") || !strings.Contains(out, r.Source.URL) {
				t.Errorf("the table lacks rule %s", r.ID)
			}
		}
		for arr := range p.Arrangements {
			if !strings.Contains(out, "### Declared as `"+arr+"`") {
				t.Errorf("the table lacks arrangement %s of %s", arr, p.ID)
			}
		}
	}
	// RETENTION.md is that output, checked in so it can be read without the tool.
	onDisk, err := os.ReadFile("RETENTION.md")
	if err != nil || string(onDisk) != out {
		t.Errorf("RETENTION.md is out of date; regenerate it with: go run . rules > RETENTION.md (err %v)", err)
	}
	var packs []engine.Pack
	code, js, _ := cli("rules", "--json")
	if err := json.Unmarshal([]byte(js), &packs); code != 0 || err != nil || len(packs) != len(builtin(t).Packs()) {
		t.Errorf("rules --json: exit %d, err %v, %d packs", code, err, len(packs))
	}
	got := 0
	for _, p := range packs {
		got += len(p.Rules)
	}
	if got != n {
		t.Errorf("rules --json holds %d rules, want %d", got, n)
	}

	defer func() { now = time.Now }()
	checked := checkedDate(t, "anthropic-api")
	now = func() time.Time { return checked.AddDate(0, 0, 7) }
	if code, _, errOut := cli("rules", "--max-age", "35"); code != 0 || errOut != "" {
		t.Errorf("fresh rules: exit %d %q", code, errOut)
	}
	now = func() time.Time { return checked.AddDate(0, 0, 60) }
	if code, _, errOut := cli("rules", "--max-age", "35"); code != 1 || !strings.Contains(errOut, "pack anthropic-api") || !strings.Contains(errOut, "pack openai-api") {
		t.Errorf("stale rules must fail the check: exit %d %q", code, errOut)
	}
	if code, _, _ := cli("rules", "extra"); code != 2 {
		t.Errorf("an unexpected argument: exit %d", code)
	}
}

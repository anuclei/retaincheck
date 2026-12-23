package main

// Tests added after an independent review found ways the tool could be
// wrong. Every fixture is synthetic.

import (
	"encoding/json"
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/anuclei/retaincheck/internal/engine"
)

// "ok" must mean nothing outlasts the arrangement. A response stored with no
// stated upper limit is not ok under standard terms, whatever else is true.
func TestOpenEndedStorageIsNeverOK(t *testing.T) {
	std := []string{"--declare", hostO + "=standard", "--fact", hostO + ":api-call-logging=per-call"}
	for name, line := range map[string]string{
		"a response with store left out": resp(""),
		"a response with store true":     resp(`"store":true`),
		"a chat completion with store":   chat(`"store":true`),
	} {
		code, out, _ := cli(append([]string{"scan", write(t, "s.jsonl", line+"\n")}, std...)...)
		if code != 1 || strings.Contains(out, "RESULT: ok") {
			t.Errorf("%s: exit %d\n%s", name, code, out)
		}
	}
	// No rule may call a request ok, or merely note it, while saying the
	// data has no time limit.
	for _, p := range builtin(t).Packs() {
		for _, r := range p.Rules {
			if r.Kept != nil && r.Kept.OpenEnded && r.Verdict != engine.VerdictOutside {
				t.Errorf("rule %s keeps data with no time limit but its verdict is %s", r.ID, r.Verdict)
			}
			if r.Verdict == engine.VerdictOK && r.Kept.Days > 30 {
				t.Errorf("rule %s is ok but keeps data for %d days", r.ID, r.Kept.Days)
			}
		}
	}
}

// Under Legacy ZDR one fact can flip every answer, so without it nothing passes.
func TestLegacyZDRNeedsTheWorkspaceFact(t *testing.T) {
	p := write(t, "s.jsonl", msg("claude-sonnet-5-6", "")+"\n")
	if code, out, _ := cli("scan", p, "--declare", hostA+"=legacy-zdr"); code != 3 || !strings.Contains(out, "anthropic.zdr.workspace-retention-undeclared") {
		t.Errorf("no fact: exit %d\n%s", code, out)
	}
	if code, _, _ := cli("scan", p, "--declare", hostA+"=legacy-zdr", "--fact", hostA+":workspace-retention=zdr"); code != 0 {
		t.Errorf("retention off: exit %d", code)
	}
	code, out, _ := cli("scan", p, "--declare", hostA+"=legacy-zdr", "--fact", hostA+":workspace-retention=30-day")
	if code != 1 || !strings.Contains(out, "up to 30 days: prompts and outputs (1 request)") || strings.Contains(out, "not kept after the response") {
		t.Errorf("retention on must report 30 days and must not also say not kept: exit %d\n%s", code, out)
	}
}

func TestHARThatRepeatsItsStructureIsRefused(t *testing.T) {
	files := `{"request":{"method":"POST","url":"https://` + hostA + `/v1/files","headers":[]}}`
	plain := `{"request":{"method":"POST","url":"https://` + hostA + `/v1/messages","headers":[],"postData":{"text":"{\"model\":\"claude-sonnet-5-6\",\"max_tokens\":1,\"messages\":[]}"}}}`
	p := write(t, "dup.har", `{"log":{"entries":[`+files+`],"entries":[`+plain+`]}}`)
	code, out, errOut := cli("scan", p, "--declare", hostA+"=standard")
	if code != 2 || strings.Contains(out, "RESULT") || !strings.Contains(errOut, "ambiguous") {
		t.Errorf("want a refusal, got exit %d\n%s%s", code, out, errOut)
	}
	// A byte-order mark is fine.
	q := write(t, "bom.har", "\xef\xbb\xbf"+`{"log":{"entries":[`+plain+`]}}`)
	if code, out, _ := cli("scan", q, "--declare", hostA+"=standard"); code != 0 || !strings.Contains(out, "1 request read") {
		t.Errorf("BOM: exit %d\n%s", code, out)
	}
}

// A request to the provider's name over http, on another port, or with an
// encoded path did not go to the provider's API as documented.
func TestLookAlikeURLsAreNotTheProvider(t *testing.T) {
	body := `{"model":"claude-sonnet-5-6","max_tokens":1,"messages":[]}`
	for _, u := range []string{
		"http://" + hostA + "/v1/messages",
		"https://" + hostA + ":8443/v1/messages",
		"http://API.Anthropic.COM:8443/v1/messages",
		"https://" + hostA + "/v1%2Fmessages",
		"https://" + hostA + "/v1/messages/",
		"https://" + hostA + "//v1/messages",
		"https://" + hostA + "./v1/messages",
		"https://user@" + hostA + ".evil.invalid/v1/messages",
	} {
		_, js, _ := cli("scan", write(t, "s.jsonl", env("POST", u, body)+"\n"), "--declare", hostA+"=standard", "--json")
		var rep engine.Report
		if err := json.Unmarshal([]byte(js), &rep); err != nil || len(rep.Results) != 1 {
			t.Fatalf("%s: report is not JSON: %v", u, err)
		}
		res := rep.Results[0]
		// A trailing slash is the same documented path; everything else is not.
		wantOK := u == "https://"+hostA+"/v1/messages/"
		if (res.Verdict == "ok") != wantOK {
			t.Errorf("%s: verdict %s (%v)", u, res.Verdict, ids(res))
		}
	}
	if _, rep := jsonReport(t, env("post", "https://API.Anthropic.com:443/v1/messages", body)+"\n"); rep.Results[0].Verdict != "ok" {
		t.Errorf("case in the host and method, and the default port, are not differences: %+v", rep.Results[0])
	}
}

func TestFlagsAreBoundedAndFactsAreNotSilentlyIgnored(t *testing.T) {
	p := write(t, "s.jsonl", msg("claude-sonnet-5-6", "")+"\n")
	for _, args := range [][]string{
		{"scan", p, "--declare", hostA + "=standard", "--max-line-bytes", "9223372036854775807"},
		{"scan", p, "--declare", hostA + "=standard", "--max-rule-age", "200000"},
		{"rules", "--max-age", "200000"},
		{"scan", p, "--fact", hostA + ":workspace-retention=zdr"}, // a fact with no declaration
	} {
		if code, out, _ := cli(args...); code != 2 || strings.Contains(out, "RESULT") {
			t.Errorf("%v: want exit 2, got %d", args[1:], code)
		}
	}
	// A fact that no rule of the declared arrangement uses is called out.
	code, out, _ := cli("scan", p, "--declare", hostA+"=standard", "--fact", hostA+":workspace-retention=zdr")
	if code != 0 || !strings.Contains(flat(out), "warning: the fact "+hostA+":workspace-retention has no effect under the arrangement \"standard\"") {
		t.Errorf("exit %d\n%s", code, out)
	}
}

func TestHelpVersionAndShortErrors(t *testing.T) {
	for _, arg := range []string{"help", "--help", "-h"} {
		code, out, errOut := cli(arg)
		if code != 0 || !strings.Contains(out, "Usage:") || errOut != "" {
			t.Errorf("%s: exit %d", arg, code)
		}
	}
	code, out, _ := cli("version")
	if code != 0 || !strings.Contains(out, "retaincheck") || !strings.Contains(out, pack(t, "openai-api").Checked) {
		t.Errorf("version: exit %d %q", code, out)
	}
	// A mistyped flag gets its error and a pointer, not the whole usage text.
	code, _, errOut := cli("scan", "x.jsonl", "--declair", "x")
	if code != 2 || strings.Count(errOut, "\n") > 3 || !strings.Contains(errOut, "retaincheck help") {
		t.Errorf("flag typo: exit %d, %d lines:\n%s", code, strings.Count(errOut, "\n"), errOut)
	}
}

// The text report says where an unrecognized item is, as the README promises.
func TestTextReportSaysWhere(t *testing.T) {
	line := msg("claude-sonnet-5-6", `"synthetic_field":1,"tools":[{"name":"t","input_schema":{}},{"type":"synthetic_tool"}]`)
	_, out, _ := cli("scan", write(t, "s.jsonl", line+"\n"), "--declare", hostA+"=standard")
	for _, want := range []string{"where: body field 4", "where: tools[1].type"} {
		if !strings.Contains(out, want) {
			t.Errorf("report lacks %q\n%s", want, out)
		}
	}
}

// The README's coverage table must show the date the rules were checked, so
// that re-checking the rules cannot leave the front page stale.
func TestREADMEShowsTheCheckedDates(t *testing.T) {
	readme, err := os.ReadFile("README.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range builtin(t).Packs() {
		for _, h := range p.Hosts {
			found := false
			for _, l := range strings.Split(string(readme), "\n") {
				if strings.HasPrefix(l, "| `"+h+"`") && strings.Contains(l, "| "+p.Checked+" |") {
					found = true
				}
			}
			if !found {
				t.Errorf("README.md's coverage table does not show %s as checked on %s", h, p.Checked)
			}
		}
	}
}

// The binary must not be able to reach the network or run programs. This
// asks the Go toolchain what the program really links, which a search of the
// source text cannot establish.
func TestBinaryLinksNoNetworkOrExec(t *testing.T) {
	out, err := exec.Command("go", "list", "-deps", ".").Output()
	if err != nil {
		t.Skipf("go list is not available: %v", err)
	}
	deps := strings.Fields(string(out))
	if len(deps) < 20 {
		t.Fatalf("go list returned only %d packages", len(deps))
	}
	for _, d := range deps {
		if d == "net" || strings.HasPrefix(d, "net/http") || d == "net/smtp" || d == "net/rpc" || d == "crypto/tls" || d == "os/exec" || d == "plugin" ||
			(strings.Contains(d, ".") && !strings.HasPrefix(d, "github.com/anuclei/retaincheck")) {
			t.Errorf("the binary links %s", d)
		}
	}
}

// --standard is the short way to say "I have no special agreement". It is a
// declaration the user makes, and an explicit --declare still wins.
func TestStandardShortcut(t *testing.T) {
	lines := msg("claude-sonnet-5-6", "") + "\n" + resp(`"store":false`) + "\n"
	p := write(t, "s.jsonl", lines)
	code, out, _ := cli("scan", p, "--standard")
	if code != 0 || strings.Count(out, "declared standard") < 2 {
		t.Errorf("exit %d\n%s", code, out)
	}
	// Without it, and with no --declare, nothing is assumed.
	if code, out, _ := cli("scan", p); code != 3 || !strings.Contains(out, engine.EngNoDeclaration) {
		t.Errorf("no declaration: exit %d\n%s", code, out)
	}
	code, out, _ = cli("scan", p, "--standard", "--declare", hostA+"=legacy-zdr", "--fact", hostA+":workspace-retention=zdr")
	if code != 0 || !strings.Contains(out, "declared legacy-zdr") || !strings.Contains(out, hostO+" (pack openai-api, checked "+pack(t, "openai-api").Checked+"; declared standard)") {
		t.Errorf("an explicit declaration must win for its host: exit %d\n%s", code, out)
	}
	// A fact can follow --standard without a --declare for that host.
	if code, _, errOut := cli("scan", p, "--standard", "--fact", hostO+":api-call-logging=per-call"); code != 0 {
		t.Errorf("fact with --standard: exit %d %s", code, errOut)
	}
}

// demo shows a report from built-in, made-up requests. It always succeeds.
func TestDemo(t *testing.T) {
	code, out, errOut := cli("demo")
	if code != 0 || errOut != "" {
		t.Fatalf("exit %d %q", code, errOut)
	}
	for _, want := range []string{"made-up requests", "retaincheck scan FILE --standard", "built-in demo: 9 requests read", "WHAT IS KEPT", "FINDINGS", "until you delete them"} {
		if !strings.Contains(out, want) {
			t.Errorf("demo output lacks %q", want)
		}
	}
	if code, _, _ := cli("demo", "extra"); code != 2 {
		t.Errorf("demo with an argument: exit %d", code)
	}
}

// The recording script must at least parse, under the old bash macOS ships.
func TestRecordScriptParses(t *testing.T) {
	for _, sh := range []string{"/bin/bash", "bash"} {
		if _, err := exec.LookPath(sh); err != nil {
			continue
		}
		if out, err := exec.Command(sh, "-n", "scripts/record.sh").CombinedOutput(); err != nil {
			t.Errorf("%s -n scripts/record.sh: %v\n%s", sh, err, out)
		}
	}
	info, err := os.Stat("scripts/record.sh")
	if err != nil || info.Mode()&0o111 == 0 {
		t.Errorf("scripts/record.sh must exist and be executable (err %v)", err)
	}
}

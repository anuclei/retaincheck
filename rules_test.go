package main

// Every fixture in this file is synthetic: written by hand for these tests,
// never captured from a real API call or a real customer.

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/anuclei/retaincheck/internal/engine"
	"github.com/anuclei/retaincheck/internal/input"
	"github.com/anuclei/retaincheck/packs"
)

const (
	hostA = "api.anthropic.com"
	hostO = "api.openai.com"
	hostT = "api.typesafe.ai"
	hostG = "api.grok.com"
	hostC = "api.cloudflare.com"
)

// ruleCase is one request and what the rule under test must make of it.
type ruleCase struct {
	rule  string // rule the case is about
	kind  string // match, near-miss or unknown
	host  string
	arr   string // arrangement to declare; empty means the host's ZDR one
	facts map[string]string
	line  string
	want  string   // the request's verdict
	has   []string // finding ids that must be present
	lacks []string // finding ids that must be absent
}

func env(method, url, body string) string {
	if body == "" {
		return fmt.Sprintf(`{"method":%q,"url":%q,"headers":{}}`, method, url)
	}
	return fmt.Sprintf(`{"method":%q,"url":%q,"headers":{},"body":%s}`, method, url, body)
}

// msg is a Messages request with extra top-level JSON members.
func msg(model, extra string) string {
	if extra != "" {
		extra = "," + extra
	}
	return env("POST", "https://"+hostA+"/v1/messages",
		fmt.Sprintf(`{"model":%q,"max_tokens":16,"messages":[{"role":"user","content":"synthetic"}]%s}`, model, extra))
}

func chat(extra string) string {
	if extra != "" {
		extra = "," + extra
	}
	return env("POST", "https://"+hostO+"/v1/chat/completions",
		`{"model":"synthetic-model","messages":[{"role":"user","content":"synthetic"}]`+extra+`}`)
}

func resp(extra string) string {
	if extra != "" {
		extra = "," + extra
	}
	return env("POST", "https://"+hostO+"/v1/responses", `{"model":"synthetic-model","input":"synthetic"`+extra+`}`)
}

var (
	zdrOn = map[string]string{"workspace-retention": "zdr"}
	// undeclared is for cases about a fact that was not supplied.
	undeclared = map[string]string{}
	zdrAll     = map[string]string{"workspace-retention": "zdr", "covered-model-access": "all"}
)

func facts(retention, access string) map[string]string {
	return map[string]string{"workspace-retention": retention, "covered-model-access": access}
}

// endpointCases covers a rule that an endpoint alone decides: the path and
// something under it match, a look-alike path must not, and the same path on
// a host with no pack is unknown.
func endpointCases(rule, host, path, verdict string) []ruleCase {
	return endpointCasesFor("", rule, host, path, verdict)
}

func endpointCasesFor(arr, rule, host, path, verdict string) []ruleCase {
	cs := endpointCasesRaw(rule, host, path, verdict)
	for i := range cs {
		cs[i].arr = arr
	}
	return cs
}

func endpointCasesRaw(rule, host, path, verdict string) []ruleCase {
	return []ruleCase{
		{rule: rule, kind: "match", host: host, line: env("POST", "https://"+host+path, ""), want: verdict, has: []string{rule}},
		{rule: rule, kind: "match", host: host, line: env("POST", "https://"+host+path+"/synthetic_id", ""), want: verdict, has: []string{rule}},
		// Reading or deleting what is stored sends nothing new to keep.
		{rule: rule, kind: "near-miss", host: host, line: env("GET", "https://"+host+path+"/synthetic_id", ""), want: "ok", lacks: []string{rule}},
		{rule: rule, kind: "near-miss", host: host, line: env("DELETE", "https://"+host+path+"/synthetic_id", ""), want: "ok", lacks: []string{rule}},
		{rule: rule, kind: "near-miss", host: host, line: env("POST", "https://"+host+path+"x", ""), want: "unknown", lacks: []string{rule}},
		{rule: rule, kind: "unknown", host: host, line: env("POST", "https://synthetic.invalid"+path, ""), want: "unknown",
			has: []string{engine.EngNoPack}, lacks: []string{rule}},
	}
}

func ruleCases() []ruleCase {
	const sonnet, opus, fable, mythos = "claude-sonnet-5-6", "claude-opus-5-6", "claude-fable-5-2", "claude-mythos-5"
	cs := []ruleCase{
		// --- Anthropic ---
		{rule: "anthropic.zdr.messages", kind: "match", host: hostA, line: msg(sonnet, ""), want: "ok", has: []string{"anthropic.zdr.messages"}},
		{rule: "anthropic.zdr.messages", kind: "near-miss", host: hostA,
			line: env("POST", "https://"+hostA+"/v1/messages/synthetic", `{"model":"claude-sonnet-5-6"}`), want: "unknown", lacks: []string{"anthropic.zdr.messages"}},
		{rule: "anthropic.zdr.messages", kind: "unknown", host: hostA, line: msg("claude-sonnet-9", ""), want: "unknown", has: []string{engine.EngModel}},

		{rule: "anthropic.zdr.count-tokens", kind: "match", host: hostA,
			line: env("POST", "https://"+hostA+"/v1/messages/count_tokens", `{"model":"claude-haiku-5-5","messages":[]}`), want: "ok", has: []string{"anthropic.zdr.count-tokens"}},
		{rule: "anthropic.zdr.count-tokens", kind: "near-miss", host: hostA,
			line: env("GET", "https://"+hostA+"/v1/messages/count_tokens", ""), want: "unknown", lacks: []string{"anthropic.zdr.count-tokens"}},
		{rule: "anthropic.zdr.count-tokens", kind: "unknown", host: hostA,
			line: env("POST", "https://"+hostA+"/v1/messages/count_tokens", `{"model":"claude-haiku-5-5","messages":[],"synthetic_field":1}`), want: "unknown", has: []string{engine.EngField}},

		{rule: "anthropic.zdr.skills-in-request", kind: "match", host: hostA,
			line: msg(sonnet, `"container":{"skills":[{"type":"custom","skill_id":"synthetic"}]}`), want: "outside", has: []string{"anthropic.zdr.skills-in-request"}},
		{rule: "anthropic.zdr.skills-in-request", kind: "near-miss", host: hostA,
			line: msg(sonnet, `"container":{"id":"synthetic","skills":[]}`), want: "ok", lacks: []string{"anthropic.zdr.skills-in-request"}},
		{rule: "anthropic.zdr.skills-in-request", kind: "unknown", host: hostA,
			line: msg(sonnet, `"skills":[{"skill_id":"synthetic"}]`), want: "unknown", has: []string{engine.EngField}, lacks: []string{"anthropic.zdr.skills-in-request"}},

		{rule: "anthropic.zdr.code-execution", kind: "match", host: hostA,
			line: msg(sonnet, `"tools":[{"type":"code_execution_20250825","name":"code_execution"}]`), want: "outside", has: []string{"anthropic.zdr.code-execution"}},
		{rule: "anthropic.zdr.code-execution", kind: "near-miss", host: hostA,
			line: msg(sonnet, `"tools":[{"name":"code_execution","description":"my own tool","input_schema":{"type":"object"}}]`), want: "ok", lacks: []string{"anthropic.zdr.code-execution"}},
		{rule: "anthropic.zdr.code-execution", kind: "unknown", host: hostA,
			line: msg(sonnet, `"tools":[{"type":"code_execution_20991231","name":"code_execution"}]`), want: "unknown",
			has: []string{engine.EngValue}, lacks: []string{"anthropic.zdr.code-execution"}},

		{rule: "anthropic.zdr.mcp-connector", kind: "match", host: hostA,
			line: msg(sonnet, `"mcp_servers":[{"type":"url","url":"https://synthetic.invalid","name":"s"}]`), want: "outside", has: []string{"anthropic.zdr.mcp-connector"}},
		{rule: "anthropic.zdr.mcp-connector", kind: "match", host: hostA,
			line: msg(sonnet, `"tools":[{"type":"mcp_toolset","mcp_server_name":"s"}]`), want: "outside", has: []string{"anthropic.zdr.mcp-connector"}},
		{rule: "anthropic.zdr.mcp-connector", kind: "near-miss", host: hostA,
			line: msg(sonnet, `"mcp_servers":[]`), want: "ok", lacks: []string{"anthropic.zdr.mcp-connector"}},
		{rule: "anthropic.zdr.mcp-connector", kind: "unknown", host: hostA,
			line: msg(sonnet, `"mcp_server":[{"name":"s"}]`), want: "unknown", has: []string{engine.EngField}, lacks: []string{"anthropic.zdr.mcp-connector"}},

		// The omitted field is the problem: these versions do not default to direct calls.
		{rule: "anthropic.zdr.web-dynamic-filtering", kind: "match", host: hostA,
			line: msg(sonnet, `"tools":[{"type":"web_search_20260209","name":"web_search"}]`), want: "outside", has: []string{"anthropic.zdr.web-dynamic-filtering"}},
		{rule: "anthropic.zdr.web-dynamic-filtering", kind: "match", host: hostA,
			line: msg(sonnet, `"tools":[{"type":"web_fetch_20260318","name":"web_fetch","allowed_callers":["direct","code_execution_20260120"]}]`),
			want: "outside", has: []string{"anthropic.zdr.web-dynamic-filtering"}},
		{rule: "anthropic.zdr.web-dynamic-filtering", kind: "near-miss", host: hostA,
			line: msg(sonnet, `"tools":[{"type":"web_search_20260209","name":"web_search","allowed_callers":["direct"]}]`), want: "ok", lacks: []string{"anthropic.zdr.web-dynamic-filtering"}},
		{rule: "anthropic.zdr.web-dynamic-filtering", kind: "near-miss", host: hostA,
			line: msg(sonnet, `"tools":[{"type":"web_search_20250305","name":"web_search"},{"type":"web_fetch_20250910","name":"web_fetch"}]`),
			want: "ok", lacks: []string{"anthropic.zdr.web-dynamic-filtering"}},
		// A later version than any listed is inside the documented range, so
		// the rule still applies, and the version itself is also reported.
		{rule: "anthropic.zdr.web-dynamic-filtering", kind: "match", host: hostA,
			line: msg(sonnet, `"tools":[{"type":"web_search_20270101","name":"web_search"}]`), want: "outside",
			has: []string{"anthropic.zdr.web-dynamic-filtering", engine.EngValue}},
		{rule: "anthropic.zdr.web-dynamic-filtering", kind: "unknown", host: hostA,
			line: msg(sonnet, `"tools":[{"type":"web_search_20270101","name":"web_search","allowed_callers":["direct"]}]`), want: "unknown",
			has: []string{engine.EngValue}, lacks: []string{"anthropic.zdr.web-dynamic-filtering"}},
		{rule: "anthropic.zdr.web-dynamic-filtering", kind: "near-miss", host: hostA,
			line: msg(sonnet, `"tools":[{"type":"web_search_20260209_beta","name":"web_search"}]`), want: "unknown", lacks: []string{"anthropic.zdr.web-dynamic-filtering"}},

		// The publisher of a fetched site is a third party, whatever the tool's version or callers.
		{rule: "anthropic.zdr.web-fetch-publishers", kind: "match", host: hostA,
			line: msg(sonnet, `"tools":[{"type":"web_fetch_20250910","name":"web_fetch"}]`), want: "ok", has: []string{"anthropic.zdr.web-fetch-publishers"}},
		{rule: "anthropic.zdr.web-fetch-publishers", kind: "match", host: hostA,
			line: msg(sonnet, `"tools":[{"type":"web_fetch_20260318","name":"web_fetch","allowed_callers":["direct"]}]`), want: "ok",
			has: []string{"anthropic.zdr.web-fetch-publishers"}, lacks: []string{"anthropic.zdr.web-dynamic-filtering"}},
		{rule: "anthropic.zdr.web-fetch-publishers", kind: "near-miss", host: hostA,
			line: msg(sonnet, `"tools":[{"type":"web_search_20250305","name":"web_search"}]`), want: "ok", lacks: []string{"anthropic.zdr.web-fetch-publishers"}},
		{rule: "anthropic.zdr.web-fetch-publishers", kind: "near-miss", host: hostA,
			line: msg(sonnet, `"tools":[{"name":"web_fetch","description":"my own tool","input_schema":{"type":"object"}}]`), want: "ok",
			lacks: []string{"anthropic.zdr.web-fetch-publishers"}},
		{rule: "anthropic.zdr.web-fetch-publishers", kind: "unknown", host: hostA,
			line: msg(sonnet, `"tools":[{"type":"web_fetch_20991231","name":"web_fetch","allowed_callers":["direct"]}]`), want: "unknown",
			has: []string{engine.EngValue}, lacks: []string{"anthropic.zdr.web-fetch-publishers"}},

		{rule: "anthropic.zdr.message-threads", kind: "match", host: hostA,
			line: msg(sonnet, `"thread":{"previous_message_id":"synthetic"}`), want: "outside", has: []string{"anthropic.zdr.message-threads"}},
		{rule: "anthropic.zdr.message-threads", kind: "near-miss", host: hostA, line: msg(sonnet, `"thread":null`), want: "ok", lacks: []string{"anthropic.zdr.message-threads"}},
		{rule: "anthropic.zdr.message-threads", kind: "unknown", host: hostA, line: msg(sonnet, `"threads":{"id":"synthetic"}`), want: "unknown",
			has: []string{engine.EngField}, lacks: []string{"anthropic.zdr.message-threads"}},

		{rule: "anthropic.zdr.structured-outputs", kind: "match", host: hostA,
			line: msg(sonnet, `"output_config":{"format":{"type":"json_schema","schema":{}}}`), want: "ok", has: []string{"anthropic.zdr.structured-outputs"}},
		{rule: "anthropic.zdr.structured-outputs", kind: "match", host: hostA,
			line: msg(sonnet, `"tools":[{"name":"t","strict":true,"input_schema":{"type":"object"}}]`), want: "ok", has: []string{"anthropic.zdr.structured-outputs"}},
		{rule: "anthropic.zdr.structured-outputs", kind: "near-miss", host: hostA,
			line: msg(sonnet, `"output_config":{"effort":"low"},"tools":[{"name":"t","strict":false,"input_schema":{"type":"object"}}]`), want: "ok",
			lacks: []string{"anthropic.zdr.structured-outputs"}},
		{rule: "anthropic.zdr.structured-outputs", kind: "unknown", host: hostA,
			line: msg(sonnet, `"output_format":{"type":"json_schema"}`), want: "unknown", has: []string{engine.EngField}, lacks: []string{"anthropic.zdr.structured-outputs"}},

		{rule: "anthropic.zdr.cache-diagnostics", kind: "match", host: hostA,
			line: msg(sonnet, `"diagnostics":{"previous_message_id":"synthetic"}`), want: "ok", has: []string{"anthropic.zdr.cache-diagnostics"}},
		{rule: "anthropic.zdr.cache-diagnostics", kind: "near-miss", host: hostA, line: msg(sonnet, `"diagnostics":null`), want: "ok", lacks: []string{"anthropic.zdr.cache-diagnostics"}},
		{rule: "anthropic.zdr.cache-diagnostics", kind: "unknown", host: hostA, line: msg(sonnet, `"diagnostic":{}`), want: "unknown",
			has: []string{engine.EngField}, lacks: []string{"anthropic.zdr.cache-diagnostics"}},

		// Retention switched on covers every model in the workspace.
		{rule: "anthropic.zdr.workspace-retention-on", kind: "match", host: hostA, facts: facts("30-day", "none"), line: msg(sonnet, ""), want: "outside",
			has: []string{"anthropic.zdr.workspace-retention-on"}},
		{rule: "anthropic.zdr.workspace-retention-on", kind: "match", host: hostA, facts: map[string]string{"workspace-retention": "30-day"}, line: msg(opus, ""), want: "outside",
			has: []string{"anthropic.zdr.workspace-retention-on"}, lacks: []string{"anthropic.zdr.workspace-retention-undeclared", "anthropic.zdr.opus-5-6-not-eligible"}},
		{rule: "anthropic.zdr.workspace-retention-on", kind: "near-miss", host: hostA, facts: zdrOn, line: msg(sonnet, ""), want: "ok", lacks: []string{"anthropic.zdr.workspace-retention-on"}},
		{rule: "anthropic.zdr.workspace-retention-on", kind: "unknown", host: hostA, facts: map[string]string{"workspace-retention": "30-day"},
			line: msg("claude-synthetic-1", ""), want: "outside", has: []string{"anthropic.zdr.workspace-retention-on", engine.EngModel}},

		// Whether a workspace has retention switched on changes every answer,
		// so without that fact nothing under Legacy ZDR is judged.
		{rule: "anthropic.zdr.workspace-retention-undeclared", kind: "match", host: hostA, facts: undeclared, line: msg(sonnet, ""), want: "unknown",
			has: []string{"anthropic.zdr.workspace-retention-undeclared"}},
		{rule: "anthropic.zdr.workspace-retention-undeclared", kind: "match", host: hostA, facts: map[string]string{"covered-model-access": "all"}, line: msg(mythos, ""), want: "unknown",
			has: []string{"anthropic.zdr.workspace-retention-undeclared"}},
		{rule: "anthropic.zdr.workspace-retention-undeclared", kind: "near-miss", host: hostA, facts: zdrOn, line: msg(sonnet, ""), want: "ok",
			lacks: []string{"anthropic.zdr.workspace-retention-undeclared"}},
		{rule: "anthropic.zdr.workspace-retention-undeclared", kind: "near-miss", host: hostA, facts: undeclared, line: env("POST", "https://"+hostA+"/v1/files", ""), want: "outside",
			lacks: []string{"anthropic.zdr.workspace-retention-undeclared"}},
		{rule: "anthropic.zdr.workspace-retention-undeclared", kind: "unknown", host: hostA, facts: undeclared, line: msg("claude-opus-5-7", ""), want: "unknown",
			has: []string{engine.EngModel, "anthropic.zdr.workspace-retention-undeclared"}},

		{rule: "anthropic.zdr.covered-model-access-undeclared", kind: "match", host: hostA, facts: zdrOn, line: msg(fable, ""), want: "unknown",
			has: []string{"anthropic.zdr.covered-model-access-undeclared"}},
		{rule: "anthropic.zdr.covered-model-access-undeclared", kind: "near-miss", host: hostA, facts: zdrAll, line: msg(fable, ""), want: "ok",
			lacks: []string{"anthropic.zdr.covered-model-access-undeclared"}},
		{rule: "anthropic.zdr.covered-model-access-undeclared", kind: "unknown", host: hostA, facts: zdrOn, line: msg("claude-fable-6", ""), want: "unknown",
			has: []string{engine.EngModel}, lacks: []string{"anthropic.zdr.covered-model-access-undeclared"}},

		{rule: "anthropic.zdr.opus-5-6-not-eligible", kind: "match", host: hostA, facts: facts("zdr", "none"), line: msg(opus, ""), want: "blocked",
			has: []string{"anthropic.zdr.opus-5-6-not-eligible"}},
		{rule: "anthropic.zdr.opus-5-6-not-eligible", kind: "near-miss", host: hostA, facts: facts("zdr", "none"), line: msg("claude-opus-5-5", ""), want: "ok",
			lacks: []string{"anthropic.zdr.opus-5-6-not-eligible"}},
		{rule: "anthropic.zdr.opus-5-6-not-eligible", kind: "near-miss", host: hostA, facts: facts("zdr", "opus-5-6"), line: msg(opus, ""), want: "ok",
			lacks: []string{"anthropic.zdr.opus-5-6-not-eligible"}},
		{rule: "anthropic.zdr.opus-5-6-not-eligible", kind: "unknown", host: hostA, facts: facts("zdr", "none"), line: msg("claude-opus-5-6-synthetic", ""), want: "unknown",
			has: []string{engine.EngModel}, lacks: []string{"anthropic.zdr.opus-5-6-not-eligible"}},

		{rule: "anthropic.zdr.fable-mythos-not-authorized", kind: "match", host: hostA, facts: facts("zdr", "opus-5-6"), line: msg(fable, ""), want: "blocked",
			has: []string{"anthropic.zdr.fable-mythos-not-authorized"}},
		{rule: "anthropic.zdr.fable-mythos-not-authorized", kind: "match", host: hostA, facts: facts("zdr", "none"), line: msg(mythos, ""), want: "blocked",
			has: []string{"anthropic.zdr.fable-mythos-not-authorized"}},
		{rule: "anthropic.zdr.fable-mythos-not-authorized", kind: "near-miss", host: hostA, facts: zdrAll, line: msg(mythos, ""), want: "ok",
			lacks: []string{"anthropic.zdr.fable-mythos-not-authorized"}},
		{rule: "anthropic.zdr.fable-mythos-not-authorized", kind: "near-miss", host: hostA, facts: facts("zdr", "opus-5-6"), line: msg(opus, ""), want: "ok",
			lacks: []string{"anthropic.zdr.fable-mythos-not-authorized"}},
		{rule: "anthropic.zdr.fable-mythos-not-authorized", kind: "unknown", host: hostA, facts: facts("zdr", "none"), line: msg("claude-mythos-6", ""), want: "unknown",
			has: []string{engine.EngModel}, lacks: []string{"anthropic.zdr.fable-mythos-not-authorized"}},

		// "ok" for a covered model rests on the user's word; say so.
		{rule: "anthropic.zdr.covered-model-by-declaration", kind: "match", host: hostA, facts: facts("zdr", "opus-5-6"), line: msg(opus, ""), want: "ok",
			has: []string{"anthropic.zdr.covered-model-by-declaration"}},
		{rule: "anthropic.zdr.covered-model-by-declaration", kind: "near-miss", host: hostA, facts: zdrAll, line: msg(sonnet, ""), want: "ok",
			lacks: []string{"anthropic.zdr.covered-model-by-declaration"}},
		{rule: "anthropic.zdr.covered-model-by-declaration", kind: "unknown", host: hostA, facts: zdrAll, line: msg("claude-opus-5-7", ""), want: "unknown",
			has: []string{engine.EngModel}, lacks: []string{"anthropic.zdr.covered-model-by-declaration"}},

		{rule: "anthropic.zdr.fable-mythos-by-declaration", kind: "match", host: hostA, facts: zdrAll, line: msg(fable, ""), want: "ok",
			has: []string{"anthropic.zdr.fable-mythos-by-declaration"}},
		{rule: "anthropic.zdr.fable-mythos-by-declaration", kind: "near-miss", host: hostA, facts: zdrAll, line: msg(opus, ""), want: "ok",
			lacks: []string{"anthropic.zdr.fable-mythos-by-declaration"}},
		{rule: "anthropic.zdr.fable-mythos-by-declaration", kind: "unknown", host: hostA, facts: zdrAll, line: msg("claude-fable-5-3", ""), want: "unknown",
			has: []string{engine.EngModel}, lacks: []string{"anthropic.zdr.fable-mythos-by-declaration"}},

		// --- OpenAI ---
		{rule: "openai.zdr.chat-completions", kind: "match", host: hostO, line: chat(""), want: "ok", has: []string{"openai.zdr.chat-completions"}},
		{rule: "openai.zdr.chat-completions", kind: "near-miss", host: hostO,
			line: env("GET", "https://"+hostO+"/v1/chat/completions/synthetic_id", ""), want: "unknown", lacks: []string{"openai.zdr.chat-completions"}},
		{rule: "openai.zdr.chat-completions", kind: "unknown", host: hostO, line: chat(`"web_search_options":{}`), want: "unknown", has: []string{engine.EngField}},

		{rule: "openai.zdr.responses", kind: "match", host: hostO, line: resp(""), want: "ok", has: []string{"openai.zdr.responses"}},
		{rule: "openai.zdr.responses", kind: "near-miss", host: hostO,
			line: env("POST", "https://"+hostO+"/v1/responses/synthetic_id/cancel", ""), want: "unknown", lacks: []string{"openai.zdr.responses"}},
		{rule: "openai.zdr.responses", kind: "unknown", host: hostO, line: resp(`"prompt_cache_retention":"24h"`), want: "unknown", has: []string{engine.EngField}},

		// A silent change is a note, not a violation.
		{rule: "openai.zdr.store-forced-false", kind: "match", host: hostO, line: chat(`"store":true`), want: "ok", has: []string{"openai.zdr.store-forced-false"}},
		{rule: "openai.zdr.store-forced-false", kind: "match", host: hostO, line: resp(`"store":true`), want: "ok", has: []string{"openai.zdr.store-forced-false"}},
		{rule: "openai.zdr.store-forced-false", kind: "near-miss", host: hostO, line: chat(`"store":false`), want: "ok", lacks: []string{"openai.zdr.store-forced-false"}},
		{rule: "openai.zdr.store-forced-false", kind: "near-miss", host: hostO, line: resp(`"store":"true"`), want: "ok", lacks: []string{"openai.zdr.store-forced-false"}},
		{rule: "openai.zdr.store-forced-false", kind: "unknown", host: hostO, line: chat(`"stored":true`), want: "unknown",
			has: []string{engine.EngField}, lacks: []string{"openai.zdr.store-forced-false"}},

		{rule: "openai.zdr.background-mode", kind: "match", host: hostO, line: resp(`"background":true`), want: "outside", has: []string{"openai.zdr.background-mode"}},
		{rule: "openai.zdr.background-mode", kind: "near-miss", host: hostO, line: resp(`"background":false`), want: "ok", lacks: []string{"openai.zdr.background-mode"}},
		{rule: "openai.zdr.background-mode", kind: "unknown", host: hostO, line: resp(`"background":true,"background_options":{}`), want: "outside",
			has: []string{"openai.zdr.background-mode", engine.EngField}},

		{rule: "openai.zdr.conversation-field", kind: "match", host: hostO, line: resp(`"conversation":"synthetic_id"`), want: "unknown", has: []string{"openai.zdr.conversation-field"}},
		{rule: "openai.zdr.conversation-field", kind: "near-miss", host: hostO, line: resp(`"conversation":null`), want: "ok", lacks: []string{"openai.zdr.conversation-field"}},
		{rule: "openai.zdr.conversation-field", kind: "unknown", host: hostO, line: resp(`"conversations":"synthetic_id"`), want: "unknown",
			has: []string{engine.EngField}, lacks: []string{"openai.zdr.conversation-field"}},

		{rule: "openai.zdr.previous-response", kind: "match", host: hostO, line: resp(`"previous_response_id":"synthetic_id"`), want: "unknown", has: []string{"openai.zdr.previous-response"}},
		{rule: "openai.zdr.previous-response", kind: "near-miss", host: hostO, line: resp(`"previous_response_id":null`), want: "ok", lacks: []string{"openai.zdr.previous-response"}},
		{rule: "openai.zdr.previous-response", kind: "unknown", host: hostO, line: resp(`"previous_response":"synthetic_id"`), want: "unknown",
			has: []string{engine.EngField}, lacks: []string{"openai.zdr.previous-response"}},

		{rule: "openai.zdr.hosted-tools-unstated", kind: "match", host: hostO, line: resp(`"tools":[{"type":"file_search","vector_store_ids":["synthetic"]}]`), want: "unknown",
			has: []string{"openai.zdr.hosted-tools-unstated"}},
		{rule: "openai.zdr.hosted-tools-unstated", kind: "near-miss", host: hostO, line: resp(`"tools":[{"type":"function","name":"file_search"}]`), want: "ok",
			lacks: []string{"openai.zdr.hosted-tools-unstated"}},
		{rule: "openai.zdr.hosted-tools-unstated", kind: "unknown", host: hostO, line: resp(`"tools":[{"type":"file_search_v9"}]`), want: "unknown",
			has: []string{engine.EngValue}, lacks: []string{"openai.zdr.hosted-tools-unstated"}},

		// The page says what the hosted shell and the code interpreter leave behind: files in a container.
		{rule: "openai.zdr.hosted-containers", kind: "match", host: hostO, line: resp(`"tools":[{"type":"code_interpreter","container":{"type":"auto"}}]`), want: "outside",
			has: []string{"openai.zdr.hosted-containers"}, lacks: []string{"openai.zdr.hosted-tools-unstated"}},
		{rule: "openai.zdr.hosted-containers", kind: "match", host: hostO, line: resp(`"tools":[{"type":"function","name":"f"},{"type":"shell"}]`), want: "outside",
			has: []string{"openai.zdr.hosted-containers"}},
		// A shell the caller runs itself has no hosted container.
		{rule: "openai.zdr.hosted-containers", kind: "near-miss", host: hostO, line: resp(`"tools":[{"type":"local_shell"}]`), want: "unknown",
			has: []string{"openai.zdr.hosted-tools-unstated"}, lacks: []string{"openai.zdr.hosted-containers"}},
		{rule: "openai.zdr.hosted-containers", kind: "near-miss", host: hostO, line: resp(`"tools":[{"type":"function","name":"shell"}]`), want: "ok",
			lacks: []string{"openai.zdr.hosted-containers"}},
		{rule: "openai.zdr.hosted-containers", kind: "unknown", host: hostO, line: resp(`"tools":[{"type":"code_interpreter_v9"}]`), want: "unknown",
			has: []string{engine.EngValue}, lacks: []string{"openai.zdr.hosted-containers"}},

		{rule: "openai.zdr.mcp-tool", kind: "match", host: hostO, line: resp(`"tools":[{"type":"mcp","server_label":"s"}]`), want: "outside", has: []string{"openai.zdr.mcp-tool"}},
		{rule: "openai.zdr.mcp-tool", kind: "near-miss", host: hostO, line: resp(`"tools":[{"type":"function","name":"mcp"}]`), want: "ok", lacks: []string{"openai.zdr.mcp-tool"}},
		{rule: "openai.zdr.mcp-tool", kind: "unknown", host: hostO, line: resp(`"tools":[{"type":"mcp_v2"}]`), want: "unknown",
			has: []string{engine.EngValue}, lacks: []string{"openai.zdr.mcp-tool"}},

		{rule: "openai.zdr.chat-audio-output", kind: "match", host: hostO, line: chat(`"audio":{"voice":"synthetic","format":"wav"}`), want: "outside", has: []string{"openai.zdr.chat-audio-output"}},
		{rule: "openai.zdr.chat-audio-output", kind: "near-miss", host: hostO, line: chat(`"audio":null`), want: "ok", lacks: []string{"openai.zdr.chat-audio-output"}},
		{rule: "openai.zdr.chat-audio-output", kind: "unknown", host: hostO, line: chat(`"audio_out":{}`), want: "unknown",
			has: []string{engine.EngField}, lacks: []string{"openai.zdr.chat-audio-output"}},

		{rule: "openai.zdr.image-models", kind: "match", host: hostO, line: env("POST", "https://"+hostO+"/v1/images/generations", `{"model":"synthetic"}`), want: "unknown",
			has: []string{"openai.zdr.image-models"}},
		{rule: "openai.zdr.image-models", kind: "match", host: hostO, line: env("POST", "https://"+hostO+"/v1/images/edits", ""), want: "unknown", has: []string{"openai.zdr.image-models"}},
		{rule: "openai.zdr.image-models", kind: "near-miss", host: hostO, line: env("POST", "https://"+hostO+"/v1/images/variations", ""), want: "unknown",
			has: []string{engine.EngEndpoint}, lacks: []string{"openai.zdr.image-models"}},

		{rule: "openai.zdr.limits-not-captured", kind: "match", host: hostO, line: env("POST", "https://"+hostO+"/v1/decisions", ""), want: "unknown", has: []string{"openai.zdr.limits-not-captured"}},
		{rule: "openai.zdr.limits-not-captured", kind: "match", host: hostO, line: env("POST", "https://"+hostO+"/v1/live/sessions", ""), want: "unknown", has: []string{"openai.zdr.limits-not-captured"}},
		{rule: "openai.zdr.limits-not-captured", kind: "near-miss", host: hostO, line: env("POST", "https://"+hostO+"/v1/live", ""), want: "unknown",
			has: []string{engine.EngEndpoint}, lacks: []string{"openai.zdr.limits-not-captured"}},
	}

	for _, p := range []string{"/v1/embeddings", "/v1/moderations", "/v1/completions", "/v1/audio/transcriptions", "/v1/audio/translations", "/v1/audio/speech"} {
		r := "openai.zdr.stateless-endpoints"
		cs = append(cs,
			ruleCase{rule: r, kind: "match", host: hostO, line: env("POST", "https://"+hostO+p, ""), want: "ok", has: []string{r}},
			ruleCase{rule: r, kind: "near-miss", host: hostO, line: env("POST", "https://"+hostO+p+"/synthetic", ""), want: "unknown", lacks: []string{r}},
			ruleCase{rule: r, kind: "unknown", host: hostO, line: env("POST", "https://synthetic.invalid"+p, ""), want: "unknown", has: []string{engine.EngNoPack}, lacks: []string{r}},
		)
	}
	for rule, path := range map[string]string{
		"anthropic.zdr.message-batches": "/v1/messages/batches",
		"anthropic.zdr.files":           "/v1/files",
		"anthropic.zdr.skills":          "/v1/skills",
		"anthropic.zdr.mcp-tunnels":     "/v1/tunnels",
		"anthropic.zdr.user-profiles":   "/v1/user_profiles",
	} {
		cs = append(cs, endpointCases(rule, hostA, path, "outside")...)
	}
	for _, path := range []string{"/v1/agents", "/v1/sessions", "/v1/environments"} {
		cs = append(cs, endpointCases("anthropic.zdr.managed-agents", hostA, path, "outside")...)
	}
	for rule, path := range map[string]string{
		"openai.zdr.conversations":    "/v1/conversations",
		"openai.zdr.chatkit-threads":  "/v1/chatkit/threads",
		"openai.zdr.agents":           "/v1/agents",
		"openai.zdr.assistants":       "/v1/assistants",
		"openai.zdr.threads":          "/v1/threads",
		"openai.zdr.vector-stores":    "/v1/vector_stores",
		"openai.zdr.audio-voices":     "/v1/audio/voices",
		"openai.zdr.files":            "/v1/files",
		"openai.zdr.fine-tuning-jobs": "/v1/fine_tuning/jobs",
		"openai.zdr.evals":            "/v1/evals",
		"openai.zdr.batches":          "/v1/batches",
	} {
		cs = append(cs, endpointCases(rule, hostO, path, "outside")...)
	}
	for _, pk := range []struct{ host, prefix, arr string }{
		{hostA, "anthropic.zdr", ""}, {hostO, "openai.zdr", ""}, {hostA, "anthropic.standard", "standard"}, {hostO, "openai.standard", "standard"},
	} {
		host := pk.host
		for _, rule := range []string{pk.prefix + ".reads-send-no-content", pk.prefix + ".stored-objects-in-use"} {
			cs = append(cs,
				ruleCase{rule: rule, kind: "match", host: host, arr: pk.arr, line: env("GET", "https://"+host+"/v1/files?limit=1", ""), want: "ok", has: []string{rule}},
				ruleCase{rule: rule, kind: "match", host: host, arr: pk.arr, line: env("DELETE", "https://"+host+"/v1/files/synthetic_id", ""), want: "ok", has: []string{rule}},
				ruleCase{rule: rule, kind: "near-miss", host: host, arr: pk.arr, line: env("POST", "https://"+host+"/v1/files", ""), want: "outside", lacks: []string{rule}},
				// A method the rules say nothing about is not judged.
				ruleCase{rule: rule, kind: "unknown", host: host, arr: pk.arr, line: env("OPTIONS", "https://"+host+"/v1/files", ""), want: "unknown",
					has: []string{engine.EngNoEligibleRule}, lacks: []string{rule}},
			)
		}
	}
	// Stored responses and stored chat completions: reading or deleting one
	// sends nothing new. The page is silent on these under Zero Data
	// Retention, so there they are not judged.
	for _, rule := range []string{"openai.standard.reads-send-no-content", "openai.standard.stored-objects-in-use"} {
		for _, req := range [][2]string{
			{"GET", "/v1/responses/synthetic_id"}, {"DELETE", "/v1/responses/synthetic_id"},
			{"GET", "/v1/responses/synthetic_id/input_items"},
			{"GET", "/v1/chat/completions?limit=1"}, {"GET", "/v1/chat/completions/synthetic_id"},
			{"DELETE", "/v1/chat/completions/synthetic_id"}, {"GET", "/v1/chat/completions/synthetic_id/messages"},
		} {
			cs = append(cs,
				ruleCase{rule: rule, kind: "match", host: hostO, arr: "standard", line: env(req[0], "https://"+hostO+req[1], ""), want: "ok", has: []string{rule}},
				ruleCase{rule: rule, kind: "near-miss", host: hostO, line: env(req[0], "https://"+hostO+req[1], ""), want: "unknown",
					has: []string{engine.EngNoEligibleRule}, lacks: []string{rule}},
			)
		}
		for _, req := range [][2]string{
			// Requests under the same paths that send something, or that the
			// reference does not document, stay unrecognized.
			{"POST", "/v1/responses/synthetic_id/cancel"}, {"POST", "/v1/chat/completions/synthetic_id"},
			{"DELETE", "/v1/chat/completions"}, {"DELETE", "/v1/responses/synthetic_id/input_items"},
			{"GET", "/v1/responses"}, {"GET", "/v1/responses/synthetic_id/synthetic"},
		} {
			cs = append(cs, ruleCase{rule: rule, kind: "near-miss", host: hostO, arr: "standard", line: env(req[0], "https://"+hostO+req[1], ""),
				want: "unknown", has: []string{engine.EngEndpoint}, lacks: []string{rule}})
		}
	}
	// Listing or retrieving models sends no body. Neither provider's retention
	// page mentions the endpoint; the rule rests on the API reference.
	for _, pk := range []struct{ host, prefix, arr string }{
		{hostA, "anthropic.zdr", ""}, {hostO, "openai.zdr", ""}, {hostA, "anthropic.standard", "standard"}, {hostO, "openai.standard", "standard"},
	} {
		host, rule := pk.host, pk.prefix+".models-send-no-content"
		cs = append(cs,
			ruleCase{rule: rule, kind: "match", host: host, arr: pk.arr, line: env("GET", "https://"+host+"/v1/models?limit=1", ""), want: "ok", has: []string{rule}},
			ruleCase{rule: rule, kind: "match", host: host, arr: pk.arr, line: env("GET", "https://"+host+"/v1/models/synthetic-model", ""), want: "ok", has: []string{rule}},
			// Deleting a model, or anything else under the path, is not a read of a list.
			ruleCase{rule: rule, kind: "near-miss", host: host, arr: pk.arr, line: env("DELETE", "https://"+host+"/v1/models/synthetic-model", ""), want: "unknown",
				has: []string{engine.EngEndpoint}, lacks: []string{rule}},
			ruleCase{rule: rule, kind: "near-miss", host: host, arr: pk.arr, line: env("POST", "https://"+host+"/v1/models", ""), want: "unknown", lacks: []string{rule}},
			ruleCase{rule: rule, kind: "near-miss", host: host, arr: pk.arr, line: env("GET", "https://"+host+"/v1/models/synthetic-model/synthetic", ""), want: "unknown", lacks: []string{rule}},
			ruleCase{rule: rule, kind: "unknown", host: host, arr: pk.arr, line: env("GET", "https://synthetic.invalid/v1/models", ""), want: "unknown",
				has: []string{engine.EngNoPack}, lacks: []string{rule}},
		)
	}
	// A workspace with 30-day retention switched on keeps prompts and outputs;
	// a request for the model list has neither.
	cs = append(cs, ruleCase{rule: "anthropic.zdr.workspace-retention-on", kind: "near-miss", host: hostA, facts: facts("30-day", "none"),
		line: env("GET", "https://"+hostA+"/v1/models", ""), want: "ok", lacks: []string{"anthropic.zdr.workspace-retention-on"}})
	// --- TypeSafe ---
	sysone := func(host, headers, extra string) string {
		return fmt.Sprintf(`{"method":"POST","url":"https://%s/v1/systemone","headers":{%s},"body":{"model":"synthetic-model","state":"synthetic","questions":{"q":{"type":"noul","instructions":"synthetic"}}%s}}`, host, headers, extra)
	}
	const tz, ts = "typesafe.zdr.systemone", "typesafe.standard.systemone"
	cs = append(cs,
		ruleCase{rule: tz, kind: "match", host: hostT, line: sysone(hostT, "", ""), want: "ok", has: []string{tz}},
		ruleCase{rule: tz, kind: "match", host: "api.us.typesafe.ai", arr: "zdr", line: sysone("api.us.typesafe.ai", "", `,"assets":{}`), want: "ok", has: []string{tz}},
		ruleCase{rule: tz, kind: "match", host: hostT, line: sysone(hostT, `"TypeSafe-Danger-Zone-Images":"true"`, ""), want: "ok", has: []string{tz}},
		ruleCase{rule: tz, kind: "near-miss", host: hostT, line: env("POST", "https://"+hostT+"/v1/systemone/synthetic", `{"model":"synthetic-model"}`), want: "unknown",
			has: []string{engine.EngEndpoint}, lacks: []string{tz}},
		ruleCase{rule: tz, kind: "near-miss", host: hostT, line: env("GET", "https://"+hostT+"/v1/systemone", ""), want: "unknown", lacks: []string{tz}},
		// The API rejects a body field it does not list, and so does the pack.
		ruleCase{rule: tz, kind: "unknown", host: hostT, line: sysone(hostT, "", `,"store":false`), want: "unknown", has: []string{engine.EngField}},
		ruleCase{rule: tz, kind: "unknown", host: hostT, line: sysone(hostT, `"typesafe-danger-zone-images":"yes"`, ""), want: "unknown", has: []string{engine.EngHeaderToken}},
		ruleCase{rule: ts, kind: "match", host: hostT, arr: "standard", line: sysone(hostT, "", ""), want: "outside", has: []string{ts}, lacks: []string{tz}},
		ruleCase{rule: ts, kind: "near-miss", host: hostT, line: sysone(hostT, "", ""), want: "ok", lacks: []string{ts}},
		ruleCase{rule: ts, kind: "near-miss", host: hostT, arr: "standard", line: env("GET", "https://"+hostT+"/v1/models", ""), want: "ok", lacks: []string{ts}},
		ruleCase{rule: ts, kind: "unknown", host: hostT, arr: "standard", line: sysone("synthetic.invalid", "", ""), want: "unknown",
			has: []string{engine.EngNoPack}, lacks: []string{ts}},
	)
	for _, arr := range []string{"zdr", "standard"} {
		rule := "typesafe." + arr + ".models-send-no-content"
		cs = append(cs,
			ruleCase{rule: rule, kind: "match", host: hostT, arr: arr, line: env("GET", "https://"+hostT+"/v1/models", ""), want: "ok", has: []string{rule}},
			// The reference documents the list only: no single-model path.
			ruleCase{rule: rule, kind: "near-miss", host: hostT, arr: arr, line: env("GET", "https://"+hostT+"/v1/models/synthetic-model", ""), want: "unknown",
				has: []string{engine.EngEndpoint}, lacks: []string{rule}},
			ruleCase{rule: rule, kind: "near-miss", host: hostT, arr: arr, line: env("POST", "https://"+hostT+"/v1/models", ""), want: "unknown", lacks: []string{rule}},
			ruleCase{rule: rule, kind: "unknown", host: hostT, arr: arr, line: env("GET", "https://synthetic.invalid/v1/models", ""), want: "unknown",
				has: []string{engine.EngNoPack}, lacks: []string{rule}},
		)
	}
	// --- Grok ---
	gurl := "https://" + hostG
	gchat := func(extra string) string {
		return env("POST", gurl+"/v1/chat/completions", `{"model":"synthetic-model","messages":[{"role":"user","content":"synthetic"}]`+extra+`}`)
	}
	gresp := func(extra string) string {
		return env("POST", gurl+"/v1/responses", `{"model":"synthetic-model","input":"synthetic"`+extra+`}`)
	}
	g := func(rule, kind, arr, line, want string, has, lacks []string) ruleCase {
		return ruleCase{rule: rule, kind: kind, host: hostG, arr: arr, line: line, want: want, has: has, lacks: lacks}
	}
	one := func(id string) []string { return []string{id} }
	const (
		gz, gzNote, gzPrev, gzDef  = "grok.zdr.requests-not-stored", "grok.zdr.stored-responses-unavailable", "grok.zdr.previous-response", "grok.zdr.deferred"
		gzFiles, gzBatch           = "grok.zdr.files-upload", "grok.zdr.batches"
		gs, gsResp, gsFiles, gsBat = "grok.standard.requests-stored", "grok.standard.responses-stored", "grok.standard.files", "grok.standard.batches"
		field, off                 = `,"synthetic_field":1`, `,"store":false`
	)
	cs = append(cs,
		g(gz, "match", "zdr", gchat(""), "ok", one(gz), nil),
		g(gz, "match", "zdr", env("POST", gurl+"/v1/embeddings", `{"input":"synthetic"}`), "ok", one(gz), nil),
		ruleCase{rule: gz, kind: "match", host: "us.api.grok.com", arr: "zdr", line: env("POST", "https://us.api.grok.com/v1/tokenize-text", `{"text":"synthetic"}`), want: "ok", has: one(gz)},
		ruleCase{rule: gz, kind: "match", host: "api.x.ai", arr: "zdr", line: env("POST", "https://api.x.ai/v1/completions", `{"prompt":"synthetic"}`), want: "ok", has: one(gz)},
		g(gz, "near-miss", "standard", gchat(""), "ok", nil, one(gz)),
		g(gz, "near-miss", "zdr", env("POST", gurl+"/v1/chat/completionsx", `{}`), "unknown", one(engine.EngEndpoint), one(gz)),
		g(gz, "unknown", "zdr", gresp(off+field), "unknown", one(engine.EngField), nil),

		g(gzNote, "match", "zdr", gresp(""), "ok", one(gzNote), nil),
		g(gzNote, "match", "zdr", gresp(`,"store":true`), "ok", one(gzNote), nil),
		g(gzNote, "near-miss", "zdr", gresp(off), "ok", nil, one(gzNote)),
		g(gzNote, "unknown", "zdr", gresp(field), "unknown", one(engine.EngField), nil),

		g(gzPrev, "match", "zdr", gresp(off+`,"previous_response_id":"synthetic"`), "unknown", one(gzPrev), nil),
		g(gzPrev, "near-miss", "zdr", gresp(off), "ok", nil, one(gzPrev)),
		g(gzPrev, "near-miss", "standard", gresp(`,"previous_response_id":"synthetic"`), "ok", nil, one(gzPrev)),
		g(gzPrev, "unknown", "zdr", gresp(off+field), "unknown", one(engine.EngField), one(gzPrev)),

		g(gzDef, "match", "zdr", gchat(`,"deferred":true`), "blocked", one(gzDef), nil),
		g(gzDef, "near-miss", "zdr", gchat(`,"deferred":false`), "ok", nil, one(gzDef)),
		g(gzDef, "near-miss", "standard", gchat(`,"deferred":true`), "ok", nil, one(gzDef)),
		g(gzDef, "unknown", "zdr", gchat(`,"tools":[{"type":"synthetic_tool"}]`), "unknown", one(engine.EngValue), one(gzDef)),

		g(gzFiles, "match", "zdr", env("POST", gurl+"/v1/files", ""), "blocked", one(gzFiles), nil),
		g(gzFiles, "near-miss", "zdr", env("GET", gurl+"/v1/files", ""), "ok", nil, one(gzFiles)),
		// Making or revoking a public link is not an upload, and is not judged.
		g(gzFiles, "near-miss", "zdr", env("POST", gurl+"/v1/files/synthetic_id/public-url", ""), "unknown", one(engine.EngEndpoint), one(gzFiles)),
		g(gzFiles, "unknown", "zdr", env("POST", "https://synthetic.invalid/v1/files", ""), "unknown", one(engine.EngNoPack), one(gzFiles)),

		g(gzBatch, "match", "zdr", env("POST", gurl+"/v1/batches", ""), "blocked", one(gzBatch), nil),
		g(gzBatch, "match", "zdr", env("POST", gurl+"/v1/batches/synthetic_id/requests", ""), "blocked", one(gzBatch), nil),
		// The page does not say what reading a batch means once the feature is off.
		g(gzBatch, "near-miss", "zdr", env("GET", gurl+"/v1/batches/synthetic_id", ""), "unknown", one(engine.EngNoEligibleRule), one(gzBatch)),
		g(gzBatch, "unknown", "zdr", env("POST", "https://synthetic.invalid/v1/batches", ""), "unknown", one(engine.EngNoPack), one(gzBatch)),

		g(gs, "match", "standard", gchat(""), "ok", one(gs), nil),
		g(gs, "match", "standard", gresp(off), "ok", one(gs), nil),
		g(gs, "near-miss", "zdr", gchat(""), "ok", nil, one(gs)),
		g(gs, "near-miss", "standard", env("GET", gurl+"/v1/chat/completions", ""), "unknown", one(engine.EngEndpoint), one(gs)),
		g(gs, "unknown", "standard", gresp(off+field), "unknown", one(engine.EngField), nil),
		g(gs, "unknown", "standard", gchat(`,"tools":[{"type":"synthetic_tool"}]`), "unknown", one(engine.EngValue), nil),

		g(gsResp, "match", "standard", gresp(""), "ok", one(gsResp), nil),
		g(gsResp, "match", "standard", gresp(`,"store":true`), "ok", one(gsResp), nil),
		g(gsResp, "near-miss", "standard", gresp(off), "ok", nil, one(gsResp)),
		g(gsResp, "near-miss", "zdr", gresp(""), "ok", nil, one(gsResp)),
		g(gsResp, "unknown", "standard", gresp(field), "unknown", one(engine.EngField), nil),

		g(gsFiles, "match", "standard", env("POST", gurl+"/v1/files", ""), "outside", one(gsFiles), nil),
		g(gsFiles, "near-miss", "standard", env("GET", gurl+"/v1/files", ""), "ok", nil, one(gsFiles)),
		g(gsFiles, "near-miss", "standard", env("POST", gurl+"/v1/files/synthetic_id/public-url/revoke", ""), "unknown", one(engine.EngEndpoint), one(gsFiles)),
		g(gsFiles, "unknown", "standard", env("POST", "https://synthetic.invalid/v1/files", ""), "unknown", one(engine.EngNoPack), one(gsFiles)),

		g(gsBat, "match", "standard", env("POST", gurl+"/v1/batches", ""), "outside", one(gsBat), nil),
		g(gsBat, "match", "standard", env("POST", gurl+"/v1/batches/synthetic_id:cancel", ""), "outside", one(gsBat), nil),
		g(gsBat, "near-miss", "standard", env("GET", gurl+"/v1/batches/synthetic_id/results", ""), "ok", nil, one(gsBat)),
		g(gsBat, "near-miss", "standard", env("POST", gurl+"/v1/batchesx", ""), "unknown", one(engine.EngEndpoint), one(gsBat)),
		g(gsBat, "unknown", "standard", env("POST", "https://synthetic.invalid/v1/batches", ""), "unknown", one(engine.EngNoPack), one(gsBat)),
	)
	// An uploaded file attached by its id is stored server-side; a public URL is not an upload.
	const gzAttach = "grok.zdr.file-attachment"
	attach := func(host, part string) string {
		return env("POST", "https://"+host+"/v1/responses", `{"model":"synthetic-model","store":false,"input":[{"role":"user","content":[{"type":"input_text","text":"synthetic"},`+part+`]}]}`)
	}
	cs = append(cs,
		g(gzAttach, "match", "zdr", attach(hostG, `{"type":"input_file","file_id":"synthetic"}`), "blocked", one(gzAttach), nil),
		g(gzAttach, "near-miss", "zdr", attach(hostG, `{"type":"input_file","file_url":"https://synthetic.invalid/f.txt"}`), "ok", one(gz), one(gzAttach)),
		g(gzAttach, "near-miss", "zdr", attach(hostG, `{"type":"input_file","file_id":null}`), "ok", nil, one(gzAttach)),
		g(gzAttach, "near-miss", "standard", attach(hostG, `{"type":"input_file","file_id":"synthetic"}`), "ok", nil, one(gzAttach)),
		g(gzAttach, "unknown", "zdr", attach("synthetic.invalid", `{"type":"input_file","file_id":"synthetic"}`), "unknown", one(engine.EngNoPack), one(gzAttach)),
	)
	for _, arr := range []string{"zdr", "standard"} {
		hostedRule, modelsRule := "grok."+arr+".hosted-tools-unstated", "grok."+arr+".models-send-no-content"
		cs = append(cs,
			g(hostedRule, "match", arr, gresp(off+`,"tools":[{"type":"web_search"}]`), "unknown", one(hostedRule), nil),
			g(hostedRule, "match", arr, gresp(off+`,"tools":[{"type":"function"},{"type":"mcp"}]`), "unknown", one(hostedRule), nil),
			g(hostedRule, "near-miss", arr, gresp(off+`,"tools":[{"type":"function"}]`), "ok", nil, one(hostedRule)),
			g(hostedRule, "unknown", arr, gresp(off+`,"tools":[{"type":"synthetic_tool"}]`), "unknown", one(engine.EngValue), one(hostedRule)),

			g(modelsRule, "match", arr, env("GET", gurl+"/v1/models", ""), "ok", one(modelsRule), nil),
			g(modelsRule, "match", arr, env("GET", gurl+"/v1/models/synthetic-model", ""), "ok", one(modelsRule), nil),
			g(modelsRule, "near-miss", arr, env("DELETE", gurl+"/v1/models/synthetic-model", ""), "unknown", one(engine.EngEndpoint), one(modelsRule)),
			g(modelsRule, "near-miss", arr, env("GET", gurl+"/v1/language-models", ""), "unknown", one(engine.EngEndpoint), one(modelsRule)),
			g(modelsRule, "unknown", arr, env("GET", "https://synthetic.invalid/v1/models", ""), "unknown", one(engine.EngNoPack), one(modelsRule)),
		)
		for _, rule := range []string{"grok." + arr + ".reads-send-no-content", "grok." + arr + ".stored-objects-in-use"} {
			cs = append(cs,
				g(rule, "match", arr, env("GET", gurl+"/v1/files?limit=1", ""), "ok", one(rule), nil),
				g(rule, "match", arr, env("DELETE", gurl+"/v1/files/synthetic_id", ""), "ok", one(rule), nil),
				g(rule, "match", arr, env("GET", gurl+"/v1/files/synthetic_id/content", ""), "ok", one(rule), nil),
				g(rule, "near-miss", arr, env("GET", gurl+"/v1/files/synthetic_id/synthetic", ""), "unknown", one(engine.EngEndpoint), one(rule)),
				g(rule, "unknown", arr, env("GET", "https://synthetic.invalid/v1/files", ""), "unknown", one(engine.EngNoPack), one(rule)),
			)
		}
	}
	// On default terms, stored responses, deferred results and batches can be
	// read back. Under Zero Data Retention the page is silent on them.
	for _, rule := range []string{"grok.standard.reads-send-no-content", "grok.standard.stored-objects-in-use"} {
		for _, req := range [][2]string{
			{"GET", "/v1/responses/synthetic_id"}, {"DELETE", "/v1/responses/synthetic_id"}, {"GET", "/v1/responses/synthetic_id/input_items"},
			{"GET", "/v1/chat/deferred-completion/synthetic_id"}, {"GET", "/v1/batches"},
		} {
			cs = append(cs,
				g(rule, "match", "standard", env(req[0], gurl+req[1], ""), "ok", one(rule), nil),
				g(rule, "near-miss", "zdr", env(req[0], gurl+req[1], ""), "unknown", one(engine.EngNoEligibleRule), one(rule)),
			)
		}
		cs = append(cs, g(rule, "near-miss", "standard", env("POST", gurl+"/v1/responses/compact", `{}`), "unknown", one(engine.EngEndpoint), one(rule)))
	}
	// --- Cloudflare Workers AI, Clef models ---
	const cf = "cloudflare.standard.clef"
	crun := "https://" + hostC + "/client/v4/accounts/0123456789abcdef0123456789abcdef/ai/run/"
	clef := func(model, extra string) string {
		return fmt.Sprintf(`{"model":%q,"state":"synthetic","questions":{"q":{"type":"noul","instructions":"synthetic"}}%s}`, model, extra)
	}
	c := func(kind, line, want string, has, lacks []string) ruleCase {
		return ruleCase{rule: cf, kind: kind, host: hostC, line: line, want: want, has: has, lacks: lacks}
	}
	cs = append(cs,
		c("match", env("POST", crun+"@cf/cloudflare/clef", clef("clef", "")), "ok", one(cf), nil),
		c("match", env("POST", crun+"@cf/cloudflare/clef-flash", clef("clef-flash", `,"images":[]`)), "ok", one(cf), nil),
		// The published schema allows white space around the name, and the live API serves it.
		c("match", env("POST", crun+"@cf/cloudflare/clef", clef(" clef\t", "")), "ok", one(cf), nil),
		c("unknown", env("POST", crun+"@cf/cloudflare/clef", clef("c lef", "")), "unknown", one(engine.EngModel), nil),
		// One SDK sends the slashes percent-encoded, and the live API has no route for that.
		c("near-miss", env("POST", crun+"@cf%2Fcloudflare%2Fclef", clef("clef", "")), "unknown", one(engine.EngEndpoint), one(cf)),
		// Other models on the same endpoint family have their own pages and are not judged.
		c("near-miss", env("POST", crun+"@cf/meta/synthetic-model", `{"prompt":"synthetic"}`), "unknown", one(engine.EngEndpoint), one(cf)),
		c("near-miss", env("POST", crun+"@cf/cloudflare/clef-2", clef("clef", "")), "unknown", one(engine.EngEndpoint), one(cf)),
		c("near-miss", env("GET", crun+"@cf/cloudflare/clef", ""), "unknown", one(engine.EngEndpoint), one(cf)),
		// The rest of that host's API is not this pack's business.
		c("near-miss", env("GET", "https://"+hostC+"/client/v4/zones", ""), "unknown", one(engine.EngNoPack), one(cf)),
		c("unknown", env("POST", crun+"@cf/cloudflare/clef", clef("clef", `,"synthetic_field":1`)), "unknown", one(engine.EngField), nil),
		c("unknown", env("POST", crun+"@cf/cloudflare/clef", clef("clef-2", "")), "unknown", one(engine.EngModel), nil),
		// The live API refuses one model's name on the other model's URL.
		c("unknown", env("POST", crun+"@cf/cloudflare/clef", clef("clef-flash", "")), "unknown", one(engine.EngModel), nil),
		c("unknown", env("POST", crun+"@cf/cloudflare/clef-flash", clef("clef", "")), "unknown", one(engine.EngModel), nil),
	)
	cs = append(cs, standardCases()...)
	return cs
}

var arrangementFor = map[string]string{hostA: "legacy-zdr", hostO: "zdr", hostT: "zdr", hostG: "zdr", hostC: "standard"}

func builtin(t *testing.T) *engine.Engine {
	t.Helper()
	ps, err := packs.All()
	if err != nil {
		t.Fatal(err)
	}
	e, err := engine.New(ps)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

// judge runs one line through the reader and the engine, as scan does.
func judge(e *engine.Engine, decl engine.Declarations, line string) (engine.Result, error) {
	var got []engine.Result
	err := input.Read(strings.NewReader(line+"\n"), input.Options{MaxLine: 1 << 20}, func(r engine.Record) {
		got = append(got, e.Evaluate(r, decl))
	})
	if err != nil || len(got) != 1 {
		return engine.Result{}, fmt.Errorf("read %d results, err %v", len(got), err)
	}
	return got[0], nil
}

func (c ruleCase) check(e *engine.Engine) error {
	arr := c.arr
	if arr == "" {
		arr = arrangementFor[c.host]
	}
	facts := c.facts
	if facts == nil && c.host == hostA && arr == "legacy-zdr" {
		// Unless a case is about that fact, the workspace keeps Legacy ZDR.
		facts = zdrOn
	}
	decl := engine.Declarations{
		Arrangement: map[string]string{c.host: arr},
		Facts:       map[string]map[string]string{c.host: facts},
	}
	res, err := judge(e, decl, c.line)
	if err != nil {
		return err
	}
	ids := map[string]bool{}
	for _, f := range res.Findings {
		ids[f.ID] = true
	}
	if res.Verdict != c.want {
		return fmt.Errorf("verdict %s, want %s (findings %v)", res.Verdict, c.want, keys(ids))
	}
	for _, id := range c.has {
		if !ids[id] {
			return fmt.Errorf("missing finding %s (findings %v)", id, keys(ids))
		}
	}
	for _, id := range c.lacks {
		if ids[id] {
			return fmt.Errorf("finding %s must not be raised", id)
		}
	}
	return nil
}

func keys(m map[string]bool) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	return out
}

func TestRules(t *testing.T) {
	e := builtin(t)
	for i, c := range ruleCases() {
		if err := c.check(e); err != nil {
			t.Errorf("case %d, %s (%s): %v", i, c.rule, c.kind, err)
		}
	}
}

// Every rule must have a case where it matches, a near-miss and an unknown.
func TestEveryRuleHasItsThreeCases(t *testing.T) {
	have := map[string]map[string]bool{}
	for _, c := range ruleCases() {
		if have[c.rule] == nil {
			have[c.rule] = map[string]bool{}
		}
		have[c.rule][c.kind] = true
	}
	n := 0
	for _, p := range builtin(t).Packs() {
		for _, r := range p.Rules {
			n++
			for _, kind := range []string{"match", "near-miss", "unknown"} {
				// A rule on a whole endpoint family has no "unknown" input of
				// its own beyond a path the pack does not list, which the
				// near-miss already is.
				if kind == "unknown" && (r.ID == "openai.zdr.image-models" || r.ID == "openai.zdr.limits-not-captured" || r.ID == "anthropic.standard.mcp-tunnels") {
					continue
				}
				if !have[r.ID][kind] {
					t.Errorf("rule %s has no %s case", r.ID, kind)
				}
			}
		}
	}
	if n == 0 {
		t.Fatal("the packs hold no rules")
	}
	for rule := range have {
		found := false
		for _, p := range builtin(t).Packs() {
			for _, r := range p.Rules {
				if r.ID == rule {
					found = true
				}
			}
		}
		if !found {
			t.Errorf("cases exist for %s, which is not a rule", rule)
		}
	}
}

// Break each rule on purpose, by removing it, and confirm its cases notice.
func TestEveryRuleIsLoadBearing(t *testing.T) {
	raw, err := packs.Raw()
	if err != nil {
		t.Fatal(err)
	}
	cases := ruleCases()
	total := 0
	for name, data := range raw {
		var doc map[string]json.RawMessage
		if err := json.Unmarshal(data, &doc); err != nil {
			t.Fatal(err)
		}
		var rules []json.RawMessage
		if err := json.Unmarshal(doc["rules"], &rules); err != nil {
			t.Fatal(err)
		}
		for i := range rules {
			var head struct {
				ID string `json:"id"`
			}
			json.Unmarshal(rules[i], &head)
			total++
			without := append(append([]json.RawMessage{}, rules[:i]...), rules[i+1:]...)
			e := engineWith(t, raw, name, doc, without)
			failed := 0
			for _, c := range cases {
				if c.rule == head.ID && c.check(e) != nil {
					failed++
				}
			}
			if failed == 0 {
				t.Errorf("removing rule %s breaks none of its cases", head.ID)
			}
		}
	}
	if total == 0 {
		t.Fatal("the packs hold no rules")
	}
	t.Logf("removed each of %d rules in turn; every removal failed at least one case", total)
}

// engineWith builds an engine in which one pack's rules are replaced.
func engineWith(t *testing.T, raw map[string][]byte, name string, doc map[string]json.RawMessage, rules []json.RawMessage) *engine.Engine {
	t.Helper()
	changed := map[string]json.RawMessage{}
	for k, v := range doc {
		changed[k] = v
	}
	changed["rules"], _ = json.Marshal(rules)
	var ps []*engine.Pack
	for n, data := range raw {
		if n == name {
			data, _ = json.Marshal(changed)
		}
		p, err := engine.LoadPack(data)
		if err != nil {
			t.Fatal(err)
		}
		ps = append(ps, p)
	}
	e, err := engine.New(ps)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

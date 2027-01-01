package main

// Cases for the "standard" arrangement: what a provider keeps from an
// organization with no special agreement. Every fixture is synthetic.

import "github.com/anuclei/retaincheck/internal/engine"

func standardCases() []ruleCase {
	const std = "standard"
	const sonnet = "claude-sonnet-5-6"
	a := func(rule, kind, line, want string, has, lacks []string) ruleCase {
		return ruleCase{rule: rule, kind: kind, host: hostA, arr: std, line: line, want: want, has: has, lacks: lacks}
	}
	o := func(rule, kind string, facts map[string]string, line, want string, has, lacks []string) ruleCase {
		return ruleCase{rule: rule, kind: kind, host: hostO, arr: std, facts: facts, line: line, want: want, has: has, lacks: lacks}
	}
	one := func(id string) []string { return []string{id} }
	perCall := map[string]string{"api-call-logging": "per-call"}
	all := map[string]string{"api-call-logging": "all"}
	off := map[string]string{"api-call-logging": "disabled"}

	cs := []ruleCase{
		// --- Anthropic, standard terms ---
		a("anthropic.standard.messages", "match", msg(sonnet, ""), "ok", one("anthropic.standard.messages"), one("anthropic.zdr.messages")),
		a("anthropic.standard.messages", "match", env("POST", "https://"+hostA+"/v1/messages/count_tokens", `{"model":"claude-haiku-5-5","messages":[]}`), "ok", one("anthropic.standard.messages"), nil),
		// Code execution and dynamic filtering stay within the 30 days standard terms already allow.
		a("anthropic.standard.messages", "match", msg(sonnet, `"tools":[{"type":"code_execution_20250825","name":"code_execution"},{"type":"web_search_20260209","name":"web_search"}]`), "ok",
			one("anthropic.standard.messages"), []string{"anthropic.zdr.code-execution", "anthropic.zdr.web-dynamic-filtering"}),
		a("anthropic.standard.messages", "near-miss", env("POST", "https://"+hostA+"/v1/messages/synthetic", `{}`), "unknown", nil, one("anthropic.standard.messages")),
		a("anthropic.standard.messages", "unknown", msg("claude-sonnet-9", ""), "unknown", one(engine.EngModel), nil),

		a("anthropic.standard.mcp-connector", "match", msg(sonnet, `"mcp_servers":[{"type":"url","url":"https://synthetic.invalid","name":"s"}]`), "outside", one("anthropic.standard.mcp-connector"), nil),
		a("anthropic.standard.mcp-connector", "match", msg(sonnet, `"tools":[{"type":"mcp_toolset","mcp_server_name":"s"}]`), "outside", one("anthropic.standard.mcp-connector"), nil),
		a("anthropic.standard.mcp-connector", "near-miss", msg(sonnet, `"mcp_servers":[]`), "ok", nil, one("anthropic.standard.mcp-connector")),
		a("anthropic.standard.mcp-connector", "unknown", msg(sonnet, `"mcp_server":[{"name":"s"}]`), "unknown", one(engine.EngField), one("anthropic.standard.mcp-connector")),

		a("anthropic.standard.covered-model", "match", msg("claude-opus-5-6", ""), "ok", one("anthropic.standard.covered-model"), one("anthropic.zdr.workspace-retention-undeclared")),
		a("anthropic.standard.covered-model", "match", msg("claude-fable-5-2", ""), "ok", one("anthropic.standard.covered-model"), nil),
		a("anthropic.standard.covered-model", "near-miss", msg("claude-opus-5-5", ""), "ok", nil, one("anthropic.standard.covered-model")),
		a("anthropic.standard.covered-model", "unknown", msg("claude-opus-5-7", ""), "unknown", one(engine.EngModel), one("anthropic.standard.covered-model")),

		a("anthropic.standard.mcp-tunnels", "match", env("POST", "https://"+hostA+"/v1/tunnels", ""), "unknown", one("anthropic.standard.mcp-tunnels"), nil),
		a("anthropic.standard.mcp-tunnels", "near-miss", env("POST", "https://"+hostA+"/v1/tunnelsx", ""), "unknown", one(engine.EngEndpoint), one("anthropic.standard.mcp-tunnels")),

		// --- OpenAI, default terms ---
		o("openai.standard.abuse-monitoring-logs", "match", perCall, chat(""), "ok", one("openai.standard.abuse-monitoring-logs"), one("openai.zdr.chat-completions")),
		o("openai.standard.abuse-monitoring-logs", "match", nil, resp(`"store":false`), "ok", one("openai.standard.abuse-monitoring-logs"), one("openai.standard.responses-stored")),
		o("openai.standard.abuse-monitoring-logs", "match", nil, env("POST", "https://"+hostO+"/v1/embeddings", ""), "ok", one("openai.standard.abuse-monitoring-logs"), nil),
		o("openai.standard.abuse-monitoring-logs", "match", nil, env("POST", "https://"+hostO+"/v1/images/generations", ""), "ok", one("openai.standard.abuse-monitoring-logs"), one("openai.zdr.image-models")),
		o("openai.standard.abuse-monitoring-logs", "near-miss", nil, env("POST", "https://"+hostO+"/v1/moderations", ""), "ok", nil, one("openai.standard.abuse-monitoring-logs")),
		o("openai.standard.abuse-monitoring-logs", "unknown", perCall, chat(`"web_search_options":{}`), "unknown", one(engine.EngField), nil),

		// Some endpoints keep nothing at all, even under default terms.
		o("openai.standard.not-logged", "match", nil, env("POST", "https://"+hostO+"/v1/audio/transcriptions", ""), "ok", one("openai.standard.not-logged"), nil),
		o("openai.standard.not-logged", "match", nil, env("POST", "https://"+hostO+"/v1/moderations", ""), "ok", one("openai.standard.not-logged"), nil),
		o("openai.standard.not-logged", "near-miss", nil, env("POST", "https://"+hostO+"/v1/audio/speech", ""), "ok", nil, one("openai.standard.not-logged")),
		o("openai.standard.not-logged", "unknown", nil, env("POST", "https://"+hostO+"/v1/audio/transcriptions/synthetic", ""), "unknown", one(engine.EngEndpoint), one("openai.standard.not-logged")),

		// The omitted field is the problem: responses are stored unless told otherwise.
		o("openai.standard.responses-stored", "match", nil, resp(""), "outside", one("openai.standard.responses-stored"), nil),
		o("openai.standard.responses-stored", "match", nil, resp(`"store":true`), "outside", one("openai.standard.responses-stored"), one("openai.zdr.store-forced-false")),
		o("openai.standard.responses-stored", "match", nil, resp(`"background":true,"store":true`), "outside", one("openai.standard.responses-stored"), nil),
		o("openai.standard.responses-stored", "near-miss", nil, resp(`"store":false`), "ok", nil, one("openai.standard.responses-stored")),
		// Background mode without store keeps the response only briefly.
		o("openai.standard.responses-stored", "near-miss", nil, resp(`"background":true`), "ok", nil, one("openai.standard.responses-stored")),
		o("openai.standard.responses-stored", "unknown", nil, resp(`"store":false,"stored":true`), "unknown", one(engine.EngField), one("openai.standard.responses-stored")),

		o("openai.standard.chat-stored", "match", perCall, chat(`"store":true`), "outside", one("openai.standard.chat-stored"), nil),
		o("openai.standard.chat-stored", "match", nil, chat(`"store":true`), "outside", one("openai.standard.chat-stored"), one("openai.standard.chat-logging-undeclared")),
		o("openai.standard.chat-stored", "near-miss", perCall, chat(`"store":false`), "ok", nil, one("openai.standard.chat-stored")),
		// With logging disabled, store: true saves nothing.
		o("openai.standard.chat-stored", "near-miss", off, chat(`"store":true`), "ok", nil, one("openai.standard.chat-stored")),
		o("openai.standard.chat-stored", "unknown", perCall, chat(`"stored":true`), "unknown", one(engine.EngField), one("openai.standard.chat-stored")),

		o("openai.standard.chat-stored-by-setting", "match", all, chat(""), "outside", one("openai.standard.chat-stored-by-setting"), nil),
		o("openai.standard.chat-stored-by-setting", "near-miss", all, chat(`"store":false`), "ok", nil, one("openai.standard.chat-stored-by-setting")),
		o("openai.standard.chat-stored-by-setting", "near-miss", perCall, chat(""), "ok", nil, one("openai.standard.chat-stored-by-setting")),
		o("openai.standard.chat-stored-by-setting", "unknown", all, chat(`"store":false,"stored":true`), "unknown", one(engine.EngField), one("openai.standard.chat-stored-by-setting")),

		// Whether an unmarked completion is saved depends on a setting no request shows.
		o("openai.standard.chat-logging-undeclared", "match", nil, chat(""), "unknown", one("openai.standard.chat-logging-undeclared"), nil),
		o("openai.standard.chat-logging-undeclared", "near-miss", nil, chat(`"store":false`), "ok", nil, one("openai.standard.chat-logging-undeclared")),
		o("openai.standard.chat-logging-undeclared", "near-miss", off, chat(""), "ok", nil, one("openai.standard.chat-logging-undeclared")),
		o("openai.standard.chat-logging-undeclared", "unknown", nil, env("POST", "https://synthetic.invalid/v1/chat/completions", `{"model":"m","messages":[]}`), "unknown",
			one(engine.EngNoPack), one("openai.standard.chat-logging-undeclared")),

		o("openai.standard.conversation-field", "match", nil, resp(`"store":false,"conversation":"synthetic_id"`), "unknown", one("openai.standard.conversation-field"), nil),
		o("openai.standard.conversation-field", "near-miss", nil, resp(`"store":false,"conversation":null`), "ok", nil, one("openai.standard.conversation-field")),
		o("openai.standard.conversation-field", "unknown", nil, resp(`"store":false,"conversations":"synthetic_id"`), "unknown", one(engine.EngField), one("openai.standard.conversation-field")),

		o("openai.standard.mcp-tool", "match", nil, resp(`"tools":[{"type":"mcp","server_label":"s"}]`), "outside", one("openai.standard.mcp-tool"), nil),
		o("openai.standard.mcp-tool", "near-miss", nil, resp(`"store":false,"tools":[{"type":"function","name":"mcp"}]`), "ok", nil, one("openai.standard.mcp-tool")),
		// A hosted tool keeps nothing beyond the 30-day logs that the page states.
		o("openai.standard.mcp-tool", "near-miss", nil, resp(`"store":false,"tools":[{"type":"file_search","vector_store_ids":["s"]}]`), "ok", nil, []string{"openai.standard.mcp-tool", "openai.zdr.hosted-tools-unstated"}),
		o("openai.standard.mcp-tool", "unknown", nil, resp(`"store":false,"tools":[{"type":"mcp_v2"}]`), "unknown", one(engine.EngValue), one("openai.standard.mcp-tool")),
	}

	for rule, c := range map[string]struct{ path, verdict string }{
		"anthropic.standard.message-batches": {"/v1/messages/batches", "ok"},
		"anthropic.standard.skills":          {"/v1/skills", "unknown"},
		"anthropic.standard.files":           {"/v1/files", "outside"},
		"anthropic.standard.user-profiles":   {"/v1/user_profiles", "outside"},
	} {
		cs = append(cs, endpointCasesFor(std, rule, hostA, c.path, c.verdict)...)
	}
	for _, path := range []string{"/v1/agents", "/v1/sessions", "/v1/environments"} {
		cs = append(cs, endpointCasesFor(std, "anthropic.standard.managed-agents", hostA, path, "outside")...)
	}
	for rule, path := range map[string]string{
		"openai.standard.conversations":    "/v1/conversations",
		"openai.standard.chatkit-threads":  "/v1/chatkit/threads",
		"openai.standard.agents":           "/v1/agents",
		"openai.standard.assistants":       "/v1/assistants",
		"openai.standard.threads":          "/v1/threads",
		"openai.standard.vector-stores":    "/v1/vector_stores",
		"openai.standard.audio-voices":     "/v1/audio/voices",
		"openai.standard.files":            "/v1/files",
		"openai.standard.fine-tuning-jobs": "/v1/fine_tuning/jobs",
		"openai.standard.evals":            "/v1/evals",
		"openai.standard.batches":          "/v1/batches",
	} {
		cs = append(cs, endpointCasesFor(std, rule, hostO, path, "outside")...)
	}
	return cs
}

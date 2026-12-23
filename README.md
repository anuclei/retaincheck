<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="assets/retaincheck-on-dark.png">
    <img src="assets/retaincheck.png" alt="retaincheck" width="420">
  </picture>
</p>

# retaincheck

Tells you what an LLM provider keeps from the API requests you send it, for
how long, and how to stop it.

When you call an LLM API, the provider keeps your prompts and its answers for
some time. How long depends on which features the request used, and often on a
field you left out. An ordinary message is deleted within 30 days. An uploaded
file stays until you delete it. A response is stored unless you say otherwise.
None of this is shown in the API's reply.

`retaincheck scan` reads requests you have recorded and reports, for each kind
of data they leave behind: what is kept, for how long, by whom, and what would
stop it. Every line cites the page and section of the provider's documentation
it comes from, and the date that page was last checked.

If you only want the facts and have nothing to scan, read
[RETENTION.md](RETENTION.md): every rule the tool holds, as a table.

## Quick start

```bash
git clone https://github.com/anuclei/retaincheck
cd retaincheck
go build -o retaincheck .

# 1. See what a report looks like, using made-up requests built into the tool.
./retaincheck demo

# 2. Record what your own application sends, and get the report for it.
./scripts/record.sh -- python my_app.py
```

Step 2 runs your command behind a local recording proxy, scans what it sent,
prints the report and deletes the recording. It needs
[mitmproxy](https://mitmproxy.org) installed, and it works with any program
that uses the official Anthropic or OpenAI SDKs, because they read their base
URL from the environment. Replace `python my_app.py` with whatever starts
your program.

Already have a recording? Scan it directly:

```bash
./retaincheck scan capture.har --standard
```

`--standard` says you have each provider's standard terms, which is what you
have unless you arranged something else. See
[Which arrangement do I have?](#which-arrangement-do-i-have)

## Requirements

- **Go 1.26 or newer**, to build or install. Nothing else is needed to scan:
  there are no dependencies outside the standard library.
- **For `scripts/record.sh` only:** bash (the old version macOS ships is
  fine) and mitmproxy. It was tested with mitmproxy 12.3.2 on macOS, against
  the official Python SDKs.
- **Platforms:** developed and tested on macOS. It should build anywhere Go
  does, but has not been run on Linux or Windows, and the script needs bash.
- **No account, API key or network access** is needed by the tool itself. It
  reads a file and prints a report.

**What this is not.** It reports what providers *document*. It cannot observe
what a provider really keeps or deletes; nothing outside the provider can. It
does not read your contract, which overrides the public documentation where
they differ. It cannot see requests you did not record. A clean result is not
a compliance finding.

## What it covers

| Host | API | What you can declare | Rules checked |
|---|---|---|---|
| `api.anthropic.com` | Claude API, direct | `standard`, `legacy-zdr` | 2026-12-23 |
| `api.openai.com` | OpenAI platform API, direct | `standard`, `zdr` | 2026-12-23 |

That is the whole list. Every other host is reported as `unknown`, including:

- the same models reached through a cloud platform (Amazon Bedrock, Google
  Cloud, Microsoft Foundry, Azure), which have their own hosts and terms;
- gateways and proxies, where the upstream provider's terms may also apply;
- self-hosted models, where there is no provider arrangement to check.

Other arrangements at these two providers (Anthropic's EFS ZDR and HIPAA
readiness; OpenAI's Modified Abuse Monitoring and its Private Safety
Processing variants) have different terms and are not covered.

## Which arrangement do I have?

Almost certainly `standard`. Zero data retention needs the provider's approval
and is something you would have asked for.

No API request or response says which arrangement applies, at either provider.
To check:

- **Anthropic:** in the Claude Console, open Data controls, then Data
  retention. An organization on standard terms shows "30-day retention" and an
  "Apply for ZDR" link.
- **OpenAI:** in the dashboard, open Settings, Organization, Data controls.
  OpenAI's documentation says the data retention tab appears only after it has
  approved the organization for Zero Data Retention or Modified Abuse
  Monitoring.

The tool never guesses this. You say it, with `--standard` or `--declare`, and
a host with neither is `unknown`.

## Install

```bash
go install github.com/anuclei/retaincheck@latest
```

That puts `retaincheck` on your path, so the commands below can drop the
`./` used in the quick start.

## Use

```bash
retaincheck scan capture.har --standard
```

`--standard` covers every host. To say something different for one host,
declare it; a declaration wins over `--standard` for that host:

```bash
retaincheck scan capture.har --standard \
  --declare api.anthropic.com=legacy-zdr \
  --fact api.anthropic.com:workspace-retention=zdr
```

Run `retaincheck help` to list every host, arrangement and fact.

### Example

`retaincheck demo` scans nine made-up requests that are built into the tool
(`testdata/synthetic.jsonl`).

```
$ retaincheck demo
built-in demo: 9 requests read
RESULT: FOUND — 2 requests keep data beyond the arrangement you declared, or would be refused under it
  ok 5, outside 2, blocked 0, unknown 2

WHAT IS KEPT, according to each provider's documentation

api.anthropic.com (pack anthropic-api, checked 2026-12-23; declared standard)
  up to 30 days: prompts and outputs (4 requests)
      to stop: A zero data retention agreement removes this. It needs Anthropic's approval: Console, Data retention, Apply for ZDR.
      source: https://privacy.claude.com/en/articles/7996866-how-long-do-you-store-my-organization-s-data (Standard Retention Timeframe), checked 2026-12-23
  29 days: batch requests and results (1 request)
      ...
  always: Content that Anthropic's automated trust and safety systems flag can be kept for up to 2 years, ...

api.openai.com (pack openai-api, checked 2026-12-23; declared standard)
  no period stated: the chat completion, saved for later retrieval (1 request)
      to stop: Set "store": false, or change the project's API call logging setting.
  until you delete them: vector stores and the file content in them (1 request)
      to stop: Delete them through the API or the dashboard; they are removed from OpenAI's servers 30 days after that.
  up to 30 days: prompts and responses, in abuse monitoring logs (1 request)
      ...

  2 requests that could not be judged or would be refused are not counted above.
```

Below that, a FINDINGS section lists each rule that fired, with the line
numbers of the requests it applies to and, for anything unrecognized, where in
the request it sits.

### What the verdicts mean

Each request also gets one verdict, measured against what you declared.

| Verdict | Meaning |
|---|---|
| `ok` | Everything in the request is recognized, and nothing is kept beyond the declared arrangement. Under `standard` that means 30 days or less, held by the provider. Under a ZDR arrangement it means not kept. |
| `outside` | Something is kept for longer than the arrangement says, with no stated time limit, or by someone else. The report says what. |
| `blocked` | The provider should refuse the request under the declared arrangement. |
| `unknown` | Something is unrecognized, unreadable, or depends on a fact you did not supply. |

`unknown` never passes. That includes a request with no recorded URL, a host
with no declaration, a host this tool has no rules for, a model, tool, body
field or beta header the rules do not list, and a line that cannot be parsed.

A `note` is information that does not change the verdict: a setting the
provider silently overrides, or a feature that keeps a small technical
artifact for a short time.

On endpoints that store things (files, batches, vector stores and the like),
only a request that sends content is `outside`. A request that only reads or
deletes stored objects is `ok` with a note: it sends nothing new, but it shows
the feature is in use. Treating reads this way is our reading; the providers
set retention by feature, not by HTTP method.

### Facts only you can supply

```bash
retaincheck scan requests.jsonl \
  --declare api.anthropic.com=legacy-zdr \
  --fact api.anthropic.com:workspace-retention=zdr \
  --fact api.anthropic.com:covered-model-access=opus-5-6
```

- `api.openai.com:api-call-logging` is `per-call`, `all` or `disabled`. It is
  the project's API call logging setting, and it decides whether a chat
  completion that does not set `store` is saved. Without it such requests are
  `unknown` under `standard`. New organizations default to `per-call`.
- `api.anthropic.com:workspace-retention` is `zdr` or `30-day`, and is
  required when you declare `legacy-zdr`. Anthropic lets a Legacy ZDR
  organization switch on 30-day retention for one workspace, and the setting
  then covers every model used there, so without this fact no request under
  that arrangement is judged.
- `api.anthropic.com:covered-model-access` is `none`, `opus-5-6` or `all`, for
  organizations with Legacy ZDR. Claude Opus 5.6 and the listed Claude Fable
  and Claude Mythos models require 30-day retention unless Anthropic has
  confirmed otherwise.

A fact that no rule uses under the arrangement you declared is reported as a
warning, so a mistyped or misplaced one does not pass silently.

A declaration applies to the whole file. Retention is set per workspace at
Anthropic and per organization or project at OpenAI, and a request does not say
which one it came from, so scan each one's requests separately.

### Exit status

| Code | Meaning |
|---|---|
| `0` | Every request is `ok`. |
| `1` | At least one request is `outside` or `blocked`. |
| `2` | The scan could not run. |
| `3` | Nothing was found, but at least one request is `unknown`, or no requests were read. |

"Found something" and "cannot tell" are separate codes. When a file has both,
the status is `1` and the report shows both counts. An empty file does not
pass: checking nothing is not the same as finding nothing.

`--json` prints the report as data: what you declared, the summary of what is
kept, each provider's standing caveats, and one entry per request. It lists at
most 20 unrecognized fields or values per request.

## Getting requests to scan

The tool needs the request as it was sent: the URL, the headers and the body.
Most logging tools do not keep all three, so the reliable way is to record
your own traffic.

### Record with the script

```bash
./scripts/record.sh -- python my_app.py
```

This is the quick start's step 2. It listens on two local ports, one in front
of each provider, and runs your command with `ANTHROPIC_BASE_URL` and
`OPENAI_BASE_URL` pointing at them. Options go before the `--`:

- `--keep capture.har` keeps the recording instead of deleting it.
- `--port 9000` changes the two ports it uses (9000 and 9001).
- Anything else is passed to `retaincheck scan` in place of `--standard`.

A client that does not read those two variables is not recorded. The script
says so when it records nothing; set that client's base URL yourself, as
below.

### Record by hand

This was tested with mitmproxy 12.3.2. Run a reverse proxy in front of the
provider, writing a HAR file when it exits:

```bash
mitmdump --mode reverse:https://api.anthropic.com -p 8089 --set hardump=capture.har
```

Point your client at `http://127.0.0.1:8089` instead of the provider (in the
official Python SDKs, the `base_url` argument; for OpenAI's, add `/v1`). Run
your application, stop mitmdump with Ctrl-C, then:

```bash
retaincheck scan capture.har --declare api.anthropic.com=standard
```

The capture records the provider's real address, not the proxy's, so the tool
recognizes the host.

**A capture contains your API key and your prompts.** Treat it like a secret,
keep it out of version control, and delete it when you are done. retaincheck
never prints either, but the file itself holds them. This removes the API key
and the provider's answers:

```bash
jq 'del(.log.entries[].response)
    | .log.entries[].request.headers |= map(select(.name | ascii_downcase | IN("x-api-key", "authorization", "cookie") | not))
    | del(.log.entries[].request.cookies, .log.entries[].request.queryString)
    | .log.entries[].request.url |= sub("\\?.*$"; "")' capture.har > capture-clean.har
```

It does not remove your prompts, which are in the request bodies the tool has
to read. A cleaned capture is still not safe to share. It also removes the
response status, which the tool can otherwise use (see below).

### Other sources

- **HAR files** from other tools are read directly. A file is treated as HAR
  when its name ends in `.har` or its content starts like one; `--format`
  overrides that. A capture from a browser's developer tools will include
  requests the tool has no rules for, such as preflight (OPTIONS) requests
  and calls to other sites, and those are reported as `unknown`.
- **JSON lines**, one request per line:

  ```json
  {"method": "POST", "url": "https://api.anthropic.com/v1/messages", "headers": {"anthropic-beta": "..."}, "body": {"model": "...", "messages": []}, "status": 200}
  ```

  `url` must be absolute. `headers` is an object, or a list of
  `{"name", "value"}` pairs. `body` is a JSON object or a string containing
  one. `status` is optional.
- **Bare request bodies** with no URL are `unknown`, because a body does not
  say where it was sent and many hosts accept requests shaped like another
  provider's. If you know where a file of bodies went, say so with `--url`.
  They are then judged against that host's rules, but they still cannot reach
  `ok`, because their headers were not recorded.

Each line must hold one whole request. A request spread over several lines is
read as several broken ones.

If headers were not recorded, a request is `unknown`. Both providers switch
features on through a header, and a header token the rules do not list means
a feature they know nothing about. No rule today depends on a header alone,
so this is caution, not a known gap. The report counts how many requests
"would be ok if headers had been recorded"; that count does not change the
exit status. A recorder that writes an empty header list is taken at its
word, so make sure yours really records them.

### When the response was recorded too

A HAR file includes each response's status code, and a JSON line may. The tool
uses it in one way: to check itself. If a rule says the provider refuses a
request and the recording shows the provider served it, the request is
reported as `unknown` with the finding `engine.prediction-contradicted`. Either
the declaration is wrong or the rule is. If it is the rule, please open an
issue.

An error response excuses nothing. A request the provider answered with an
error is still judged as sent.

## What it does not do

- **It does not print what it reads.** The report contains line numbers, rule
  ids, and the names of hosts, endpoints and models that the rules already
  list. It never contains body content, header values, URL paths or query
  strings, or credentials, and that holds for error messages too. Something
  unrecognized is described by where it is ("body field 3", "tools[2].type"),
  not by what it says.
- **It makes no network calls** and sends no telemetry. It does not call a
  provider, check your account or fetch rule updates.
- **It only reads.** The input is opened read-only and nothing is written
  anywhere.
- **It does not scan source code** or probe a live API.

## Limits

- **The rules age.** The providers' pages changed in ways that affect these
  rules roughly monthly during 2026, and all of them moved to new URLs at
  least once. Every rule carries the date it was checked, and the scan warns
  when rules are older than `--max-rule-age` (45 days by default). A warning
  does not change the result. Treat an old build's answers with suspicion,
  and see [CONTRIBUTING.md](CONTRIBUTING.md) for how the rules are re-checked.
- **It is strict about what it recognizes.** Identifiers are matched exactly,
  or against a version range the documentation states. A new model, a new
  tool version or a body field the rules do not list makes a request
  `unknown` until the rules are updated. On the Claude API this includes
  `temperature`, `top_p` and `top_k`: the current Messages reference does not
  list them, and the model tested (Claude Haiku 5.5) rejects them. Requests to
  older models that still send them will be `unknown`.
- **A URL must be the provider's real endpoint**: https, the default port, and
  the documented path. A request to the same host name over http, on another
  port, or with an encoded path is `unknown`.
- **It does not look inside message content.** A message that refers to an
  uploaded file by id is not flagged; the upload itself is, if it was
  recorded.
- **Some things the documentation does not say.** OpenAI's page gives no
  period for a saved chat completion, does not say what the `conversation`
  field stores, and under ZDR is silent on `previous_response_id` and on most
  hosted tools. Those are reported as "no period stated" or `unknown`, not
  guessed.
- **The model is not checked on OpenAI's endpoints**, because OpenAI's page
  sets retention by endpoint, not by model.
- **Not covered at all:** WebSocket traffic such as realtime sessions, what a
  gateway sent upstream, and Anthropic's rejection of browser (cross-origin)
  calls from ZDR organizations.
- **What was tested against a live API.** With an Anthropic organization on
  standard terms: that the tool recognizes what the API accepts and calls
  `unknown` what the API rejects, on a small set of requests. Not tested: the
  `blocked` rules, which need an organization under Legacy ZDR, and anything
  at OpenAI. Rules about how long data is kept cannot be tested from outside
  at all.
- The whole report is held in memory. A line longer than `--max-line-bytes`
  (16 MiB by default) is reported as `unknown` and skipped. A HAR file is read
  whole and may be at most 1 GiB.

## How the rules are kept

Rules are data, in `packs/`: one JSON file per host and API. Each rule has an
id, the arrangement it applies to, what it matches, a verdict, what is kept
and for how long, how to stop it, a source URL and section, the date it was
checked, and a short reason in our own words.

- `retaincheck rules` prints them all as a table. [RETENTION.md](RETENTION.md)
  is that output, and a test fails if the two differ.
- `retaincheck rules --max-age 35` exits 1 when any rule has gone unchecked
  for longer than that.
- `retaincheck version` prints the date each host's rules were last checked.
- The engine in `internal/engine` contains no provider names; a test fails if
  one appears in Go code.
- A test removes each rule in turn and confirms that a test case for it then
  fails, so no rule is present without being exercised.

Corrections are welcome, especially from people who can see what a provider
really does under an arrangement this project's maintainers do not have. See
[CONTRIBUTING.md](CONTRIBUTING.md).

## License

MIT

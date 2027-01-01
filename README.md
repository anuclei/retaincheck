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

The same rules are on Hugging Face as a dataset, one row per rule, for loading
into a notebook or a table of your own:
[anuclei/llm-retention-rules](https://huggingface.co/datasets/anuclei/llm-retention-rules).
It is an export, so it can be behind this repository. Its card says which
commit it was made from and when the rules were last checked.

The tests for the rules are there too, as requests with their expected
verdicts, for checking another program against this one:
[anuclei/retention-cases](https://huggingface.co/datasets/anuclei/retention-cases).
It is also an export, and its card says which commit it was made from.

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

<p align="center">
  <img src="assets/screenshot-kept.png" alt="The first part of the report from retaincheck demo: for each provider, what is kept, for how long, and how to stop it" width="820">
</p>

That is the first part of what step 1 prints. The images on this page are
rendered from the tool's real output; nothing in them is mocked up.

Step 2 runs your command behind a local recording proxy, scans what it sent,
prints the report and deletes the recording. It needs
[mitmproxy](https://mitmproxy.org) installed, and it works with any program
that uses the official Anthropic, OpenAI, TypeSafe or Cloudflare SDKs,
because they read their base URL from the environment; for Grok and other
clients see [Record with the script](#record-with-the-script). Replace `python my_app.py` with whatever starts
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
| `api.typesafe.ai` | TypeSafe System One API, direct | `standard`, `zdr` | 2026-12-23 |
| `api.us.typesafe.ai` | The same, processed in the United States only | `standard`, `zdr` | 2026-12-23 |
| `api.grok.com` | Grok API, direct | `standard`, `zdr` | 2026-12-23 |
| `us.api.grok.com` | The same, processed in the United States only | `standard`, `zdr` | 2026-12-23 |
| `api.x.ai` | The same, under the host name its documentation used before | `standard`, `zdr` | 2026-12-23 |
| `api.cloudflare.com` | Workers AI REST API, the Clef and Clef Flash models only | `standard` | 2026-12-23 |

That is the whole list. Every other host is reported as `unknown`, including:

- the same models reached through a cloud platform (Amazon Bedrock, Google
  Cloud, Microsoft Foundry, Azure), which have their own hosts and terms;
- gateways and proxies, where the upstream provider's terms may also apply;
- self-hosted models, where there is no provider arrangement to check.

Other arrangements at these providers (Anthropic's EFS ZDR and HIPAA
readiness; OpenAI's Modified Abuse Monitoring and its Private Safety
Processing variants) have different terms and are not covered.

## Which arrangement do I have?

Almost certainly `standard`. Zero data retention needs the provider's approval
and is something you would have asked for.

No API request or response says which arrangement applies, at any of these
providers. To check:

- **Anthropic:** in the Claude Console, open Data controls, then Data
  retention. An organization on standard terms shows "30-day retention" and an
  "Apply for ZDR" link.
- **OpenAI:** in the dashboard, open Settings, Organization, Data controls.
  OpenAI's documentation says the data retention tab appears only after it has
  approved the organization for Zero Data Retention or Modified Abuse
  Monitoring.
- **TypeSafe:** zero data retention is enabled for an account by TypeSafe,
  on request. Its pages do not say where the console shows the setting.
- **Cloudflare Workers AI:** there is nothing to check. Its data usage page
  makes not keeping inputs and outputs the default for every account, so
  `standard` is the only arrangement.
- **Grok:** in the Console, open Team Settings. The Zero Data Retention row
  shows an "Active" badge when it is on. This is the one provider whose API
  also says so: its documentation says every response carries an
  `x-zero-data-retention` header set to `true` or `false`. When your
  recording includes response headers, the tool reads it and checks your
  declaration against it (see
  [When the response was recorded too](#when-the-response-was-recorded-too)).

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

### Reading the report

The report has three parts, shown in the image under
[Quick start](#quick-start) and in full by `retaincheck demo`:

- **WHAT IS KEPT** is the answer. For each provider it lists every kind of
  data your requests leave behind, longest-lived first: the period, what it
  is, how many requests cause it, and how to stop it. Lines marked `always`
  are things the provider may keep whatever you send.
- **FINDINGS** lists each rule that fired, with the line numbers of the
  requests it applies to and, for anything unrecognized, where in the request
  it sits.
- **SOURCES** gives the page and section behind every numbered reference,
  with the date it was last checked.

### What the verdicts mean

Each request also gets one verdict, measured against what you declared.

| Verdict | Meaning |
|---|---|
| `ok` | Everything in the request is recognized, and nothing is kept beyond the declared arrangement. Under `standard` that means 30 days or less, held by the provider. Under a ZDR arrangement it means your prompts and responses are not kept; where the provider documents something else it holds briefly, such as a cache, the report says so. |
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

Listing or retrieving models (`GET /v1/models`) is `ok` at every provider.
This is also our reading, and it rests on less: no provider's retention
page mentions that endpoint. The API references document no request body for
it, so there is no prompt or other content to keep.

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

This is the quick start's step 2. It listens on five local ports, one in
front of each provider, and runs your command with these variables pointing
at them:

| Provider | Recorded host | Set for its SDK | Always set |
|---|---|---|---|
| Anthropic | `api.anthropic.com` | `ANTHROPIC_BASE_URL` | `RETAINCHECK_URL_ANTHROPIC` |
| OpenAI | `api.openai.com` | `OPENAI_BASE_URL` | `RETAINCHECK_URL_OPENAI` |
| Grok | `api.grok.com` | none | `RETAINCHECK_URL_GROK` |
| TypeSafe | `api.typesafe.ai` | `TYPESAFE_BASE_URL` | `RETAINCHECK_URL_TYPESAFE` |
| Cloudflare | `api.cloudflare.com` | `CLOUDFLARE_BASE_URL` | `RETAINCHECK_URL_CLOUDFLARE` |

The SDK variables are the ones each provider's own SDK reads for its base
URL, taken from the published packages (`typesafe-sdk` 0.7.6 and
`@typesafe-ai/sdk` 0.7.0; `cloudflare` 5.11.0 for Python). Neither Grok SDK
reads one: `@grok/sdk` 0.2.17 takes a `baseURL` option in code, so pass it
`process.env.RETAINCHECK_URL_GROK`, and the Python `xai-sdk` speaks gRPC,
which this proxy does not record. The `RETAINCHECK_URL_` values already end
in the path each SDK expects (`/v1` for OpenAI and Grok, `/client/v4` for
Cloudflare).

Options go before the `--`:

- `--keep capture.har` keeps the recording instead of deleting it.
- `--port 9000` changes the five ports it uses (9000 to 9004).
- Anything else is passed to `retaincheck scan` in place of `--standard`.

<p align="center">
  <img src="assets/screenshot-record.png" alt="A run of scripts/record.sh: it records one request made by a small program and prints the report for it" width="820">
</p>

In that run, `my_app.py` was a five-line program that asks the OpenAI SDK for
one chat completion with `"store": true`, using a made-up API key. OpenAI
rejected the call, which is why the report carries the note about a recorded
error; the request is judged as sent, and the finding is what a real call
would get.

A client that reads none of those variables is not recorded. The script says
so when it records nothing; give that client the matching `RETAINCHECK_URL_`
value as its base URL. The script fronts one host per provider: the regional
hosts (`api.us.typesafe.ai`, `us.api.grok.com`) and `api.x.ai` are recorded
by hand, as below.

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
response status and headers, which the tool can otherwise use (see below).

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
  one. `status` is optional, and so is `response_headers`, which takes
  either form `headers` does.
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

A HAR file also includes each response's headers, and a JSON line may, as
`response_headers`. The tool reads them for one thing: a header in which the
provider itself reports the arrangement that applied to the request. Today
only Grok's pack names one, `x-zero-data-retention`. If the header agrees
with what you declared, the report says so with the note
`engine.declaration-confirmed`. If it disagrees, the request was judged
under the wrong arrangement, so it is `unknown` with the finding
`engine.declaration-contradicted`, which names the arrangement the provider
reported; correct the declaration and scan again. A value the pack does not
list is `unknown` too (`engine.unrecognized-arrangement-signal`). A
recording without the header claims nothing either way, and your declaration
stands. No other response header is read, and none is ever printed.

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
  sets retention by endpoint, not by model. The same goes for TypeSafe.
- **The Grok pack covers part of the API.** It judges chat completions,
  responses, legacy completions, embeddings, tokenizing, models, files,
  batches and deferred completions. Images, video, voice, collections,
  skills and the Anthropic-compatible `/v1/messages` are `unknown`, and so
  is any Responses request that enables a tool other than a function: the
  pages read give no retention for them. The rules rest on the developer
  documentation; the legal pages on `x.ai` could not be fetched. A team on a
  negotiated enterprise agreement is not covered. The live chat completions
  endpoint accepts body fields its reference does not list, so on that
  endpoint an unlisted field is a note (`engine.unlisted-field`), not
  `unknown`. The cost is that a real field xAI adds there without
  documenting it would be noted, not stopped. Every other Grok endpoint
  still treats an unlisted field as `unknown`, because only chat completions
  was tried.
- **Cloudflare is covered for two models only.** The pack judges
  `@cf/cloudflare/clef` and `@cf/cloudflare/clef-flash` called through
  `api.cloudflare.com`. Every other Workers AI model, the OpenAI-compatible
  endpoints, and anything sent through AI Gateway (a different host, which
  can log and cache what passes through it) is `unknown`. The published
  schema allows white space around the `model` value and the live API serves
  it, so the pack ignores that padding and nothing else. The model path
  must be spelled with plain slashes. Cloudflare's Python SDK (5.11.0)
  percent-encodes them in `ai.run` (`@cf%2Fcloudflare%2Fclef`), and the live
  API answers that with 400 "No route for that URI", with or without a
  proxy in between; such a request is `unknown`.
- **TypeSafe on default terms is always `outside`.** Its agreements give the
  retention period as the term of your agreement, not a number of days, so
  no request can be `ok` unless zero data retention is enabled for the
  account. The only description of what that covers is in TypeSafe's privacy
  policy, which says it does not govern business customers' inputs; the rule
  says so. A multipart request (images sent as file parts) is `unknown`,
  because the tool reads JSON bodies only.
- **Not covered at all:** WebSocket traffic such as realtime sessions, what a
  gateway sent upstream, and Anthropic's rejection of browser (cross-origin)
  calls from ZDR organizations.
- **What was tested against a live API.** With an Anthropic organization on
  standard terms: that the tool recognizes what the API accepts and calls
  `unknown` what the API rejects, on a small set of requests. Not tested: the
  `blocked` rules, which need an organization under Legacy ZDR. With an
  OpenAI project, a TypeSafe account, a Grok team and a Cloudflare account
  on default terms: the same, on a smaller set of requests. Grok's
  `x-zero-data-retention` header was seen on live responses with the value
  `false`, on a team without ZDR; `true` has never been seen. The
  recording script was run against all five providers with requests that
  carried no key, and then around programs that made served calls through
  the Anthropic, OpenAI and TypeSafe SDKs and to Grok over plain HTTP. The
  Cloudflare SDK reached the API through the script with a real token and
  was refused there, for the reason given under Limits. Neither Grok SDK
  was run. On that run Grok's header read `false`, a `standard` declaration
  was reported as confirmed and a `zdr` one as contradicted. Nothing was tested under any zero data retention
  arrangement. Rules about how long data is kept cannot be tested from
  outside at all.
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
- A scheduled job runs that check twice a month and opens an issue for the
  maintainer when it fails.
- `retaincheck version` prints the date each host's rules were last checked.
- The engine in `internal/engine` contains no provider names; a test fails if
  one appears in Go code.
- A test removes each rule in turn and confirms that a test case for it then
  fails, so no rule is present without being exercised.

Corrections are welcome, especially from people who can see what a provider
really does under an arrangement this project's maintainers do not have. See
[CONTRIBUTING.md](CONTRIBUTING.md).

## Security

If you find a way to make the tool print what it reads, call out, or write a
file, report it privately. See [SECURITY.md](SECURITY.md).

## License

MIT

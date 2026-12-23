# Contributing

The most useful contribution is a correction to a rule. The rules are this
project's whole value, and they go out of date.

## Report a wrong or stale rule

Open an issue with:

- the rule id (the report prints it, and so does [RETENTION.md](RETENTION.md));
- the provider page and section that says something different;
- the date you read it.

If you can see what a provider really does under an arrangement, that is worth
more than any reading of the documentation. In particular:

- a request the tool calls `blocked` that the provider served, or the reverse;
- a finding of `engine.prediction-contradicted` in your own scan;
- a finding of `engine.declaration-contradicted` when you are sure of your
  declaration;
- behavior under Anthropic Legacy ZDR or OpenAI Zero Data Retention, which the
  maintainers have not been able to test.

Do not paste request bodies, API keys or captures into an issue. The rule id,
the endpoint and the status code are enough.

## Re-check the rules

The rules should be re-read against their sources about once a month. That
is the job of the maintainer named in `.github/CODEOWNERS`; anyone else is
welcome to do it and send a pull request.

A scheduled job (`.github/workflows/rules-fresh.yml`) runs
`retaincheck rules --max-age 35` twice a month. When any rule has gone 35
days without a check it opens an issue, assigned to that maintainer, and
adds to the same issue on later runs until it is closed. GitHub switches
scheduled workflows off after 60 days without activity in a repository, so
do not rely on it alone: `retaincheck version` shows the dates, and every
scan warns when they are old.

To re-check a pack:

1. Run `retaincheck rules --json` and collect the source URLs.
2. Read each page. Follow redirects, and if a page has moved, update the URL.
3. For each rule, confirm the section still says what the rule says. Check
   the lists too: models, tool types, endpoints and beta headers in `vocab`
   and `endpoints`.
4. Change what is wrong. Set `checked` on the pack to today's date only when
   every rule in it has been confirmed. A rule confirmed on a different date
   takes its own `checked`.
5. Update the date in the coverage table at the top of `README.md`.
6. Run `go run . rules > RETENTION.md`, then `go test ./...`. The tests fail
   if `RETENTION.md` or the README's dates do not match the packs.

## Rules for rules

- A rule says what the documentation says, in our own words, with the page and
  section. It never fills a gap with a guess. If the page does not say, the
  verdict is `unknown` or the period is "no period stated".
- Match exact identifiers, or a version range the documentation states. No
  prefix or substring matching.
- An `ok` or `outside` rule must say what is kept and for how long.
- Every rule needs a case where it matches, a near-miss that must not match,
  and an input that is unrecognized. `go test` fails without them, and fails
  if removing the rule breaks no test.
- No provider names in Go code. They belong in `packs/`.
- Three pack settings loosen or extend the checks, and each needs evidence
  from the provider, not convenience. `"unlisted_fields": "accepted"` on an
  endpoint turns an unlisted body field from `unknown` into a note; use it
  only where the live API has been seen to serve a made-up field name.
  `"trim": true` on a model ignores white space around the name; use it only
  where the provider's schema allows that. `arrangement_header` names a
  response header in which the provider reports the arrangement; it needs
  the documentation page and section that says so.

## Add a provider

A pack is one host and one API. The same model on another host is another
pack, with its own terms. Start from an existing file in `packs/`, and read
`internal/engine/pack.go` for what each field means. The engine should not
need to change; if it seems to, open an issue first.

## Report a security problem

Not here: see [SECURITY.md](SECURITY.md).

## Everything else

- Fixtures are synthetic. Never commit a real capture.
- The tool makes no network calls, writes no files and prints nothing from its
  input. Tests check all three (what the binary links, a search of the source
  for file-writing calls, and a marker planted throughout hostile input); keep
  them passing, and add to them when you add a new way for input to reach
  output.
- Go standard library only.

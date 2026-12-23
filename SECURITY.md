# Security

## What counts

retaincheck reads recordings that hold API keys and prompts. Its promises are
that it prints nothing from what it reads, makes no network calls and writes
no files. A way to break any of them is a security problem:

- anything from the input reaching the report, in text or `--json`: a body, a
  header value, a path, a query string, a credential;
- the binary opening a network connection, starting another program or
  writing a file;
- `scripts/record.sh` leaving a recording behind when `--keep` was not given,
  sending traffic anywhere but the provider it fronts, or listening on an
  address other than `127.0.0.1`;
- input that makes the tool report `ok` for a request it did not judge.

A rule that is wrong or out of date is not a security problem, though it
matters as much. Open an ordinary issue for it; see
[CONTRIBUTING.md](CONTRIBUTING.md).

## Reporting

Report it privately: on this repository's **Security** tab, choose **Report a
vulnerability**. Please do not open a public issue for it.

Do not attach a real recording, an API key or a prompt. A made-up input that
shows the problem is enough, and the tests in this repository show how to
build one.

This is maintained by one person. Expect an acknowledgement within a week.

## Supported versions

Fixes go into the latest release only.

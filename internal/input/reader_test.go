package input

// Every fixture here is synthetic.

import (
	"errors"
	"net/url"
	"strings"
	"testing"

	"github.com/anuclei/retaincheck/internal/engine"
	"github.com/anuclei/retaincheck/internal/jsonx"
)

func read(t *testing.T, in string, opt Options) []engine.Record {
	t.Helper()
	if opt.MaxLine == 0 {
		opt.MaxLine = 1 << 20
	}
	var out []engine.Record
	if err := Read(strings.NewReader(in), opt, func(r engine.Record) { out = append(out, r) }); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestEnvelope(t *testing.T) {
	recs := read(t, `{"method":"post","url":"HTTPS://user:secret@API.Example.Test:443/v1/talk?token=secret#frag","headers":{"X-One":"a","x-one":["b","c"]},"body":{"k":1}}`+"\r\n", Options{})
	if len(recs) != 1 {
		t.Fatalf("got %d records", len(recs))
	}
	r := recs[0]
	if r.Method != "POST" || r.Host != "api.example.test" || r.Path != "/v1/talk" || len(r.Problems) != 0 {
		t.Errorf("unexpected record: %+v", r)
	}
	if !r.HeadersRecorded || strings.Join(r.Headers["x-one"], "") != "abc" {
		t.Errorf("headers differing only in case must be kept together: %+v", r.Headers)
	}
	if !r.BodyRecorded || r.Body == nil || r.Body.Kind != jsonx.Object {
		t.Errorf("body not read: %+v", r.Body)
	}
}

// A provider's API is https on the default port. The same name over http,
// on another port, or with an encoded path went somewhere else, and must not
// be taken for the provider.
func TestOnlyTheRealEndpointKeepsItsHostName(t *testing.T) {
	for u, wantHost := range map[string]string{
		"https://api.example.test/v1/talk":      "api.example.test",
		"https://api.example.test:443/v1/talk":  "api.example.test",
		"http://api.example.test/v1/talk":       "http://api.example.test:",
		"https://api.example.test:8443/v1/talk": "https://api.example.test:8443",
		"http://api.example.test:80/v1/talk":    "http://api.example.test:80",
	} {
		r := read(t, `{"method":"POST","url":"`+u+`"}`, Options{})[0]
		if r.Host != wantHost || r.Path != "/v1/talk" {
			t.Errorf("%s: host %q path %q, want host %q", u, r.Host, r.Path, wantHost)
		}
	}
	if r := read(t, `{"method":"POST","url":"https://api.example.test/v1%2Ftalk"}`, Options{})[0]; r.Path != "/v1%2Ftalk" {
		t.Errorf("an encoded slash must stay encoded, got path %q", r.Path)
	}
}

func TestLinesAreCountedAndLimited(t *testing.T) {
	long := `{"method":"GET","url":"https://api.example.test/x","pad":"` + strings.Repeat("p", 300) + `"}`
	short := `{"method":"GET","url":"https://api.example.test/x"}`
	in := short + "\n\n" + long + "\n" + short + "\n" + long // the last line has no newline
	recs := read(t, in, Options{MaxLine: 100})
	want := []struct {
		line int
		over bool
	}{{1, false}, {3, true}, {4, false}, {5, true}}
	if len(recs) != len(want) {
		t.Fatalf("got %d records, want %d", len(recs), len(want))
	}
	for i, w := range want {
		over := len(recs[i].Problems) == 1 && recs[i].Problems[0] == engine.InOversized
		if recs[i].Line != w.line || over != w.over || (over && !recs[i].Stop) {
			t.Errorf("record %d: line %d oversized %v, want line %d oversized %v", i, recs[i].Line, over, w.line, w.over)
		}
	}
	// A line of exactly the limit is read; one byte more is not.
	exact := short + strings.Repeat(" ", 100-len(short))
	if recs := read(t, exact+"\n"+exact+" \n", Options{MaxLine: 100}); len(recs[0].Problems) != 0 || recs[1].Problems[0] != engine.InOversized {
		t.Errorf("the limit is off by one: %+v", recs)
	}
	// A line far longer than the reader's own buffer is skipped whole, and
	// the line after it is still read as its own line.
	huge := strings.Repeat("h", 300<<10)
	recs = read(t, huge+"\n"+short+"\n", Options{MaxLine: 1000})
	if len(recs) != 2 || recs[0].Problems[0] != engine.InOversized || recs[1].Line != 2 || len(recs[1].Problems) != 0 {
		t.Errorf("a huge line must not swallow or split its neighbours: %+v", recs)
	}
}

func TestDefaultURLAppliesOnlyToLinesWithoutOne(t *testing.T) {
	u, _ := url.Parse("https://api.example.test/v1/talk")
	in := `{"model":"m"}` + "\n" + `{"method":"GET","url":"https://other.example.test/x"}` + "\n"
	recs := read(t, in, Options{DefaultURL: u})
	if recs[0].Host != "api.example.test" || recs[0].Method != "POST" || recs[0].HeadersRecorded || !recs[0].BodyRecorded {
		t.Errorf("bare body: %+v", recs[0])
	}
	if recs[1].Host != "other.example.test" || recs[1].Method != "GET" {
		t.Errorf("a recorded URL must win over the default: %+v", recs[1])
	}
	if recs := read(t, `{"model":"m"}`, Options{}); !recs[0].Stop || recs[0].Problems[0] != engine.InNoURL || recs[0].Host != "" {
		t.Errorf("without a default a bare body has nowhere to be judged: %+v", recs[0])
	}
}

type failing struct{}

func (failing) Read([]byte) (int, error) { return 0, errors.New("SECRETVALUE in an I/O error") }

func TestReadErrorsCarryNoDetail(t *testing.T) {
	err := Read(failing{}, Options{MaxLine: 100}, func(engine.Record) {})
	if err != ErrRead || strings.Contains(err.Error(), "SECRET") {
		t.Errorf("got %v", err)
	}
}

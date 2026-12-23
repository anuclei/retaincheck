package input

// Every fixture here is synthetic.

import (
	"strings"
	"testing"

	"github.com/anuclei/retaincheck/internal/engine"
)

const har = `{"log":{"version":"1.2","creator":{"name":"synthetic"},"entries":[
 {"startedDateTime":"2026-01-01T00:00:00Z","request":{"method":"POST","url":"https://api.example.test/v1/talk?k=secret","httpVersion":"HTTP/2",
   "headers":[{"name":"X-Features","value":"f-1"},{"name":"x-features","value":"f-2"},{"name":"Authorization","value":"Bearer secret"}],
   "cookies":[{"name":"c","value":"secret"}],"postData":{"mimeType":"application/json","text":"{\"model\":\"m\",\"a\":1}"}},
  "response":{"status":200,"content":{"text":"secret"}}},
 {"request":{"method":"GET","url":"https://api.example.test/v1/things","headers":[]},"response":{"status":404}},
 {"request":{"method":"POST","url":"https://api.example.test/v1/talk","headers":[],"postData":{"text":"{\"a\":1,\"a\":2}"}}},
 {"request":{"method":"POST","url":"https://api.example.test/v1/talk","url":"https://other.example.test/","headers":[]}},
 {"request":"not an object"},
 {"comment":"no request at all"},
 {"request":{"method":"POST","url":"https://api.example.test/v1/upload","headers":[],"postData":{"mimeType":"multipart/form-data","text":"--boundary binary"}}}
]}}`

func TestReadHAR(t *testing.T) {
	var recs []engine.Record
	if err := ReadHAR(strings.NewReader(har), 1<<20, func(r engine.Record) { recs = append(recs, r) }); err != nil {
		t.Fatal(err)
	}
	if len(recs) != 7 {
		t.Fatalf("got %d records, want 7", len(recs))
	}
	r := recs[0]
	if r.Line != 1 || r.Method != "POST" || r.Host != "api.example.test" || r.Path != "/v1/talk" || r.Status != 200 || len(r.Problems) != 0 {
		t.Errorf("entry 1: %+v", r)
	}
	if strings.Join(r.Headers["x-features"], ",") != "f-1,f-2" || !r.BodyRecorded || r.Body == nil || r.Body.Obj["model"].S != "m" {
		t.Errorf("entry 1 headers or body: %+v %+v", r.Headers, r.Body)
	}
	if recs[1].Method != "GET" || recs[1].BodyRecorded || !recs[1].HeadersRecorded || recs[1].Status != 404 {
		t.Errorf("entry 2: %+v", recs[1])
	}
	// A duplicate key taints its own entry and no other.
	for i, wantDup := range []bool{false, false, true, true} {
		got := len(recs[i].Problems) > 0 && recs[i].Problems[0] == engine.InDuplicateKey
		if got != wantDup {
			t.Errorf("entry %d: duplicate-key finding %v, want %v (%v)", i+1, got, wantDup, recs[i].Problems)
		}
	}
	for _, i := range []int{4, 5} {
		if !recs[i].Stop || recs[i].Problems[0] != engine.InUnparseable || recs[i].Line != i+1 {
			t.Errorf("entry %d must be unreadable: %+v", i+1, recs[i])
		}
	}
	if !recs[6].BodyRecorded || recs[6].Body != nil {
		t.Errorf("a body that is not JSON is recorded but not parsed: %+v", recs[6])
	}
}

// A HAR file that repeats "log" or "entries" could hide requests in the copy
// a reader does not keep. It is refused, not half-read.
func TestReadHARRefusesAmbiguousStructure(t *testing.T) {
	entry := `{"request":{"method":"POST","url":"https://api.example.test/v1/talk","headers":[]}}`
	none := func(engine.Record) { t.Error("no record expected") }
	for _, src := range []string{
		`{"log":{"entries":[` + entry + `],"entries":[]}}`,
		`{"log":{"entries":[]},"log":{"entries":[` + entry + `]}}`,
	} {
		if err := ReadHAR(strings.NewReader(src), 1<<20, none); err != ErrAmbiguousHAR {
			t.Errorf("%.40s: got %v", src, err)
		}
	}
	// A second "request" inside one entry taints that entry.
	var recs []engine.Record
	two := `{"log":{"entries":[{"request":{"method":"POST","url":"https://api.example.test/v1/files","headers":[]},` + entry[1:] + `]}}`
	if err := ReadHAR(strings.NewReader(two), 1<<20, func(r engine.Record) { recs = append(recs, r) }); err != nil {
		t.Fatal(err)
	}
	if len(recs) != 1 || len(recs[0].Problems) == 0 || recs[0].Problems[0] != engine.InDuplicateKey {
		t.Errorf("a repeated request key must be reported: %+v", recs)
	}
	// A byte-order mark, which some exporters write, is not a reason to refuse.
	recs = nil
	if err := ReadHAR(strings.NewReader("\xef\xbb\xbf"+`{"log":{"entries":[`+entry+`]}}`), 1<<20, func(r engine.Record) { recs = append(recs, r) }); err != nil || len(recs) != 1 {
		t.Errorf("BOM: err %v, %d records", err, len(recs))
	}
}

func TestReadHARRejectsOtherFiles(t *testing.T) {
	none := func(engine.Record) { t.Error("no record expected") }
	for _, src := range []string{``, `not json SECRETVALUE`, `{"log":{}}`, `{"log":{"entries":{}}}`, `[]`, `{"method":"POST","url":"https://x.test/"}`} {
		err := ReadHAR(strings.NewReader(src), 1<<20, none)
		if err != ErrNotHAR || strings.Contains(err.Error(), "SECRET") {
			t.Errorf("%.30q: got %v", src, err)
		}
	}
	if err := ReadHAR(strings.NewReader(har), 100, none); err != ErrTooLarge {
		t.Errorf("over the limit: got %v", err)
	}
}

func TestStatusInJSONLines(t *testing.T) {
	in := `{"method":"GET","url":"https://api.example.test/x","status":429}` + "\n" +
		`{"method":"GET","url":"https://api.example.test/x","response":{"status":201}}` + "\n" +
		`{"method":"GET","url":"https://api.example.test/x","status":"200"}` + "\n" +
		`{"method":"GET","url":"https://api.example.test/x","status":99999}` + "\n"
	recs := read(t, in, Options{})
	for i, want := range []int{429, 201, 0, 0} {
		if recs[i].Status != want {
			t.Errorf("line %d: status %d, want %d", i+1, recs[i].Status, want)
		}
	}
}

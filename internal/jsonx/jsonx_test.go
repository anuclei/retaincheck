package jsonx

import (
	"strings"
	"testing"
)

func TestParseKeepsOrderAndFindsDuplicates(t *testing.T) {
	v, dup, err := Parse([]byte(`{"b":1,"a":{"x":[true,null,"s",1.5e3]},"c":2}`))
	if err != nil || dup {
		t.Fatalf("err %v dup %v", err, dup)
	}
	if strings.Join(v.Keys, "") != "bac" {
		t.Errorf("key order lost: %v", v.Keys)
	}
	if x, ok := v.Lookup("a.x"); !ok || x.Kind != Array || len(x.Arr) != 4 || x.Arr[3].S != "1.5e3" {
		t.Errorf("lookup failed: %+v", x)
	}
	if _, ok := v.Lookup("a.x.y"); ok {
		t.Error("a path through a non-object must not resolve")
	}
	for _, src := range []string{`{"a":1,"a":2}`, `{"o":{"k":1,"k":1}}`, `[{"k":1,"k":2}]`} {
		v, dup, err := Parse([]byte(src))
		if err != nil || !dup {
			t.Errorf("%s: err %v dup %v", src, err, dup)
		}
		if src == `{"a":1,"a":2}` && (v.Obj["a"].S != "2" || len(v.Keys) != 1) {
			t.Errorf("the last value is the one kept: %+v", v)
		}
	}
}

func TestParseRejectsAnythingButOneValue(t *testing.T) {
	deep := strings.Repeat("[", MaxDepth+2) + strings.Repeat("]", MaxDepth+2)
	for _, src := range []string{``, `{`, `{"a":1`, `{"a" 1}`, `{"a":1,}`, `{a:1}`, `{"a":1}{"b":2}`, `{"a":1} x`, `]`, `{"a":]}`, `nul`, `"open`, deep} {
		if _, _, err := Parse([]byte(src)); err != ErrSyntax {
			t.Errorf("%.20q: want ErrSyntax, got %v", src, err)
		}
	}
	// The error never quotes the input, unlike the standard decoder's.
	_, _, err := Parse([]byte(`{"k": SECRETVALUE}`))
	if err == nil || strings.Contains(err.Error(), "SECRET") {
		t.Errorf("error leaks input: %v", err)
	}
}

func TestEqual(t *testing.T) {
	eq := func(a, b string) bool {
		x, _, errX := Parse([]byte(a))
		y, _, errY := Parse([]byte(b))
		if errX != nil || errY != nil {
			t.Fatalf("bad fixture %s %s", a, b)
		}
		return Equal(x, y)
	}
	same := [][2]string{{`1`, `1.0`}, {`["direct"]`, `["direct"]`}, {`{"a":1,"b":[null]}`, `{"b":[null],"a":1}`}, {`true`, `true`}}
	diff := [][2]string{{`1`, `"1"`}, {`true`, `"true"`}, {`["direct"]`, `["direct","x"]`}, {`["direct"]`, `"direct"`}, {`[]`, `null`}, {`{"a":1}`, `{"a":1,"b":2}`}}
	for _, p := range same {
		if !eq(p[0], p[1]) {
			t.Errorf("%s and %s should be equal", p[0], p[1])
		}
	}
	for _, p := range diff {
		if eq(p[0], p[1]) {
			t.Errorf("%s and %s should differ", p[0], p[1])
		}
	}
}

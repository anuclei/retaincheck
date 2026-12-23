// Package jsonx parses JSON into a tree that keeps what encoding/json's
// map decoding throws away: the order of an object's keys, and whether any
// object repeated a key.
//
// Its errors never carry text from the input. The standard decoder's error
// messages quote the offending character, and the input here is recorded
// prompts and customer data.
package jsonx

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"strconv"
	"strings"
)

// Kind is the JSON type of a Value.
type Kind int

const (
	Null Kind = iota
	Bool
	Number
	String
	Array
	Object
)

// Value is one JSON value.
type Value struct {
	Kind Kind
	B    bool
	// S holds a string's text, or a number's literal as written.
	S   string
	Arr []*Value
	// Keys lists an object's keys in the order first seen.
	Keys []string
	Obj  map[string]*Value
	// Dup is set when this value, or anything inside it, repeated a key.
	Dup bool
	// OwnDup is set when this object itself repeated a key.
	OwnDup bool
}

// ErrSyntax is the only parse error. It says nothing about the input.
var ErrSyntax = errors.New("not valid JSON")

// MaxDepth bounds nesting so a hostile line cannot exhaust the stack.
const MaxDepth = 512

type parser struct {
	dec *json.Decoder
	dup bool
}

// Parse reads exactly one JSON value from data. dup reports whether any
// object, at any depth, repeated a key; the last value given is the one kept.
func Parse(data []byte) (v *Value, dup bool, err error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	p := &parser{dec: dec}
	v, err = p.value(0)
	if err != nil {
		return nil, false, ErrSyntax
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, false, ErrSyntax
	}
	return v, p.dup, nil
}

func (p *parser) value(depth int) (*Value, error) {
	if depth > MaxDepth {
		return nil, ErrSyntax
	}
	tok, err := p.dec.Token()
	if err != nil {
		return nil, ErrSyntax
	}
	switch t := tok.(type) {
	case nil:
		return &Value{Kind: Null}, nil
	case bool:
		return &Value{Kind: Bool, B: t}, nil
	case json.Number:
		return &Value{Kind: Number, S: t.String()}, nil
	case string:
		return &Value{Kind: String, S: t}, nil
	case json.Delim:
		switch t {
		case '[':
			v := &Value{Kind: Array}
			for p.dec.More() {
				el, err := p.value(depth + 1)
				if err != nil {
					return nil, err
				}
				v.Arr = append(v.Arr, el)
				v.Dup = v.Dup || el.Dup
			}
			if end, err := p.dec.Token(); err != nil || end != json.Delim(']') {
				return nil, ErrSyntax
			}
			return v, nil
		case '{':
			v := &Value{Kind: Object, Obj: map[string]*Value{}}
			for p.dec.More() {
				kt, err := p.dec.Token()
				if err != nil {
					return nil, ErrSyntax
				}
				k, ok := kt.(string)
				if !ok {
					return nil, ErrSyntax
				}
				el, err := p.value(depth + 1)
				if err != nil {
					return nil, err
				}
				v.Dup = v.Dup || el.Dup
				if _, seen := v.Obj[k]; seen {
					p.dup, v.Dup, v.OwnDup = true, true, true
				} else {
					v.Keys = append(v.Keys, k)
				}
				v.Obj[k] = el
			}
			if end, err := p.dec.Token(); err != nil || end != json.Delim('}') {
				return nil, ErrSyntax
			}
			return v, nil
		}
	}
	return nil, ErrSyntax
}

// Lookup follows a dotted path of object keys ("container.skills"). An empty
// path returns v itself.
func (v *Value) Lookup(path string) (*Value, bool) {
	cur := v
	if path == "" {
		return cur, cur != nil
	}
	for _, part := range strings.Split(path, ".") {
		if cur == nil || cur.Kind != Object {
			return nil, false
		}
		next, ok := cur.Obj[part]
		if !ok {
			return nil, false
		}
		cur = next
	}
	return cur, true
}

// Equal reports whether two values are the same JSON. Numbers compare by
// value, so 1 and 1.0 are equal; object key order does not matter.
func Equal(a, b *Value) bool {
	if a == nil || b == nil {
		return a == b
	}
	if a.Kind != b.Kind {
		return false
	}
	switch a.Kind {
	case Null:
		return true
	case Bool:
		return a.B == b.B
	case String:
		return a.S == b.S
	case Number:
		if a.S == b.S {
			return true
		}
		x, errX := strconv.ParseFloat(a.S, 64)
		y, errY := strconv.ParseFloat(b.S, 64)
		return errX == nil && errY == nil && x == y
	case Array:
		if len(a.Arr) != len(b.Arr) {
			return false
		}
		for i := range a.Arr {
			if !Equal(a.Arr[i], b.Arr[i]) {
				return false
			}
		}
		return true
	case Object:
		if len(a.Obj) != len(b.Obj) {
			return false
		}
		for k, av := range a.Obj {
			bv, ok := b.Obj[k]
			if !ok || !Equal(av, bv) {
				return false
			}
		}
		return true
	}
	return false
}

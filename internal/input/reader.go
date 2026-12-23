// Package input reads recorded requests, one JSON object per line.
//
// A line is an envelope: {"method", "url", "headers", "body"}. Nothing read
// here is ever put into an error or a message; problems are reported as
// finding ids against a line number.
package input

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"net/url"
	"strconv"
	"strings"

	"github.com/anuclei/retaincheck/internal/engine"
	"github.com/anuclei/retaincheck/internal/jsonx"
)

// Options controls reading.
type Options struct {
	// MaxLine is the longest line read, in bytes. Longer lines are skipped
	// and reported, not treated as an error.
	MaxLine int
	// DefaultURL, when set, is where lines without a "url" key were sent:
	// such a line is taken to be the body of a POST to it. The user states
	// this; it is never guessed.
	DefaultURL *url.URL
}

// ErrRead is returned when the input stops being readable. It carries no
// detail from the underlying error.
var ErrRead = errors.New("the input could not be read")

// Read calls fn once for every non-blank line, in order.
func Read(r io.Reader, opt Options, fn func(engine.Record)) error {
	br := bufio.NewReaderSize(r, 64<<10)
	line := 0
	for {
		data, tooLong, err := readLine(br, opt.MaxLine)
		if err != nil && err != io.EOF {
			return ErrRead
		}
		atEOF := err == io.EOF
		if atEOF && len(data) == 0 && !tooLong {
			return nil
		}
		line++
		if line == 1 {
			data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
		}
		if tooLong {
			fn(engine.Record{Line: line, Problems: []string{engine.InOversized}, Stop: true})
		} else if trimmed := bytes.TrimSpace(data); len(trimmed) > 0 {
			fn(parse(line, trimmed, opt))
		}
		if atEOF {
			return nil
		}
	}
}

// readLine returns the next line without its newline. When the line is
// longer than max it is consumed to its end and tooLong is set.
func readLine(br *bufio.Reader, max int) (data []byte, tooLong bool, err error) {
	for {
		chunk, readErr := br.ReadSlice('\n')
		if !tooLong {
			data = append(data, chunk...)
			if len(data) > max+1 {
				data, tooLong = nil, true
			}
		}
		if readErr == bufio.ErrBufferFull {
			continue
		}
		if !tooLong {
			data = bytes.TrimSuffix(data, []byte("\n"))
			if len(data) > max {
				data, tooLong = nil, true
			}
		}
		return data, tooLong, readErr
	}
}

func stop(line int, id string) engine.Record {
	return engine.Record{Line: line, Problems: []string{id}, Stop: true}
}

func parse(line int, data []byte, opt Options) engine.Record {
	v, _, err := jsonx.Parse(data)
	if err != nil {
		return stop(line, engine.InUnparseable)
	}
	return envelope(line, v, opt)
}

// envelope turns one parsed request object into a record.
func envelope(line int, v *jsonx.Value, opt Options) engine.Record {
	if v == nil || v.Kind != jsonx.Object {
		return stop(line, engine.InUnparseable)
	}
	dup := v.Dup
	rec := engine.Record{Line: line}
	if dup {
		rec.Problems = append(rec.Problems, engine.InDuplicateKey)
	}

	uv, hasURL := v.Obj["url"]
	if !hasURL {
		if opt.DefaultURL == nil {
			rec.Problems = append(rec.Problems, engine.InNoURL)
			rec.Stop = true
			return rec
		}
		// The whole line is a body, sent where the user said.
		rec.Method = "POST"
		rec.Host, rec.Path = hostPath(opt.DefaultURL)
		rec.BodyRecorded, rec.Body = true, v
		return rec
	}
	if uv.Kind != jsonx.String {
		return stopWith(rec, engine.InBadEnvelope)
	}
	u, err := url.Parse(uv.S)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
		return stopWith(rec, engine.InBadURL)
	}
	rec.Host, rec.Path = hostPath(u)

	mv, ok := v.Obj["method"]
	if !ok || mv.Kind == jsonx.Null {
		return stopWith(rec, engine.InNoMethod)
	}
	if mv.Kind != jsonx.String {
		return stopWith(rec, engine.InBadEnvelope)
	}
	rec.Method = strings.ToUpper(strings.TrimSpace(mv.S))

	if hv, ok := v.Obj["headers"]; ok && hv.Kind != jsonx.Null {
		h, good := headers(hv)
		if !good {
			return stopWith(rec, engine.InBadEnvelope)
		}
		rec.HeadersRecorded, rec.Headers = true, h
	}

	// The response status may be recorded as "status" or "response.status".
	for _, path := range []string{"status", "response.status"} {
		if sv, ok := v.Lookup(path); ok && sv.Kind == jsonx.Number {
			if n, err := strconv.Atoi(sv.S); err == nil && n >= 100 && n <= 599 {
				rec.Status = n
				break
			}
		}
	}

	// Response headers may be recorded as "response_headers" or
	// "response.headers", in any form request headers take.
	for _, path := range []string{"response_headers", "response.headers"} {
		if hv, ok := v.Lookup(path); ok && hv.Kind != jsonx.Null {
			h, good := headers(hv)
			if !good {
				return stopWith(rec, engine.InBadEnvelope)
			}
			rec.ResponseHeaders = h
			break
		}
	}

	if bv, ok := v.Obj["body"]; ok && bv.Kind != jsonx.Null {
		switch {
		case bv.Kind == jsonx.String && strings.TrimSpace(bv.S) == "":
			// An empty string is how some recorders write "no body".
		case bv.Kind == jsonx.String:
			// HAR and several gateways store the body as text.
			rec.BodyRecorded = true
			if inner, innerDup, err := jsonx.Parse([]byte(bv.S)); err == nil {
				rec.Body = inner
				if innerDup && !dup {
					rec.Problems = append(rec.Problems, engine.InDuplicateKey)
				}
			}
		default:
			rec.BodyRecorded, rec.Body = true, bv
		}
	}
	return rec
}

func stopWith(rec engine.Record, id string) engine.Record {
	rec.Problems = append(rec.Problems, id)
	rec.Stop = true
	return rec
}

// hostPath returns the lower-case host without its port, and the path. The
// query string and any credentials in the URL are dropped here and go no
// further.
//
// A provider's API is served over https on the default port. A request to
// the same name over http, or on another port, went somewhere else (a local
// proxy, a tunnel), so the host is marked in a way no pack can match. A path
// with percent-encoding is kept encoded for the same reason: "/v1%2Ffiles"
// is not the documented path "/v1/files".
func hostPath(u *url.URL) (string, string) {
	host := strings.ToLower(u.Hostname())
	if port := u.Port(); u.Scheme != "https" || (port != "" && port != "443") {
		host = u.Scheme + "://" + host + ":" + port
	}
	p := u.EscapedPath()
	if p == "" {
		p = "/"
	}
	return host, p
}

// headers accepts {"name": "value"}, {"name": ["v1", "v2"]} and the HAR form
// [{"name": ..., "value": ...}]. Names are lower-cased, and values recorded
// under names that differ only in case are kept together.
func headers(v *jsonx.Value) (map[string][]string, bool) {
	out := map[string][]string{}
	switch v.Kind {
	case jsonx.Object:
		for _, k := range v.Keys {
			name := strings.ToLower(strings.TrimSpace(k))
			val := v.Obj[k]
			switch val.Kind {
			case jsonx.String:
				out[name] = append(out[name], val.S)
			case jsonx.Array:
				for _, el := range val.Arr {
					if el.Kind != jsonx.String {
						return nil, false
					}
					out[name] = append(out[name], el.S)
				}
			default:
				return nil, false
			}
		}
	case jsonx.Array:
		for _, el := range v.Arr {
			if el.Kind != jsonx.Object {
				return nil, false
			}
			n, okN := el.Obj["name"]
			val, okV := el.Obj["value"]
			if !okN || !okV || n.Kind != jsonx.String || val.Kind != jsonx.String {
				return nil, false
			}
			name := strings.ToLower(strings.TrimSpace(n.S))
			out[name] = append(out[name], val.S)
		}
	default:
		return nil, false
	}
	return out, true
}

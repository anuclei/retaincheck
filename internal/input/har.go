package input

import (
	"bytes"
	"errors"
	"io"

	"github.com/anuclei/retaincheck/internal/engine"
	"github.com/anuclei/retaincheck/internal/jsonx"
)

// Errors from ReadHAR. Neither carries anything from the file.
var (
	ErrNotHAR = errors.New("the input is not a HAR file: no log.entries list was found")
	// ErrAmbiguousHAR is returned when the file repeats "log" or "entries".
	// Which copy a reader keeps is not defined, so requests could be hidden
	// in the other one; refusing is the only safe answer.
	ErrAmbiguousHAR = errors.New("the HAR file repeats a key in its own structure, so which entries it holds is ambiguous")
	ErrTooLarge     = errors.New("the HAR file is larger than the limit")
)

// ReadHAR reads an HTTP Archive (HAR 1.2), the format browser developer
// tools and several proxies export, and calls fn once per entry. A record's
// Line is the entry's position in the file, counted from 1.
//
// A HAR file is one JSON document, so unlike a JSON-lines file it is read
// whole; maxBytes bounds that.
func ReadHAR(r io.Reader, maxBytes int64, fn func(engine.Record)) error {
	data, err := io.ReadAll(io.LimitReader(r, maxBytes+1))
	if err != nil {
		return ErrRead
	}
	if int64(len(data)) > maxBytes {
		return ErrTooLarge
	}
	doc, _, err := jsonx.Parse(bytes.TrimPrefix(data, []byte("\xef\xbb\xbf")))
	if err != nil {
		return ErrNotHAR
	}
	if logv, ok := doc.Lookup("log"); doc.OwnDup || (ok && logv.OwnDup) {
		return ErrAmbiguousHAR
	}
	entries, ok := doc.Lookup("log.entries")
	if !ok || entries.Kind != jsonx.Array {
		return ErrNotHAR
	}
	for i, entry := range entries.Arr {
		line := i + 1
		req, ok := entry.Lookup("request")
		if !ok || req.Kind != jsonx.Object {
			fn(stop(line, engine.InUnparseable))
			continue
		}
		// A repeated key anywhere in the entry, including a second
		// "request", makes the whole entry ambiguous.
		entryDup := entry.Dup
		// Rebuild the request as an envelope, taking only the parts that
		// matter: four from the request, and the response's status and
		// headers. Cookies, timings and the response body are left behind.
		env := &jsonx.Value{Kind: jsonx.Object, Obj: map[string]*jsonx.Value{}, Dup: entryDup}
		for _, k := range []string{"method", "url", "headers"} {
			if v, has := req.Obj[k]; has {
				env.Keys = append(env.Keys, k)
				env.Obj[k] = v
			}
		}
		if text, has := req.Lookup("postData.text"); has && text.Kind == jsonx.String {
			env.Keys = append(env.Keys, "body")
			env.Obj["body"] = text
		}
		if st, has := entry.Lookup("response.status"); has && st.Kind == jsonx.Number {
			env.Keys = append(env.Keys, "status")
			env.Obj["status"] = st
		}
		if rh, has := entry.Lookup("response.headers"); has {
			env.Keys = append(env.Keys, "response_headers")
			env.Obj["response_headers"] = rh
		}
		fn(envelope(line, env, Options{}))
	}
	return nil
}

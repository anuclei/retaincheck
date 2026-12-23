// Package packs holds the rule packs that ship with the tool. Each JSON file
// is one pack: one API on one provider's hosts. Everything provider-specific
// lives in those files, not in Go code.
package packs

import (
	"embed"
	"sort"

	"github.com/anuclei/retaincheck/internal/engine"
)

//go:embed *.json
var files embed.FS

// Raw returns each pack's JSON by file name.
func Raw() (map[string][]byte, error) {
	entries, err := files.ReadDir(".")
	if err != nil {
		return nil, err
	}
	out := map[string][]byte{}
	for _, e := range entries {
		data, err := files.ReadFile(e.Name())
		if err != nil {
			return nil, err
		}
		out[e.Name()] = data
	}
	return out, nil
}

// All loads and validates every pack, in file-name order.
func All() ([]*engine.Pack, error) {
	raw, err := Raw()
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(raw))
	for n := range raw {
		names = append(names, n)
	}
	sort.Strings(names)
	var out []*engine.Pack
	for _, n := range names {
		p, err := engine.LoadPack(raw[n])
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, nil
}

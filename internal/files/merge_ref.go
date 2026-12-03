package files

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"

	"github.com/pelletier/go-toml/v2"
	"github.com/tailscale/hujson"
	"gopkg.in/yaml.v3"
)

// The post-condition of a merge reads the original and the result with a
// decoder that is not the codec's own scanner, so a blind spot of the scanner
// is not also a blind spot of the check. INI and bat have no reference decoder;
// their scanners are simple enough to stand for themselves.

// referenced is a codec with an independent decoder.
type referenced interface {
	reference(data []byte) (any, error)
}

func (s sectioned) reference(data []byte) (any, error) {
	if s.ref == nil {
		return nil, errNoReference
	}
	return s.ref(data)
}

func tomlReference(data []byte) (any, error) {
	var v map[string]any
	err := toml.Unmarshal(data, &v)
	return v, err
}

func yamlReference(data []byte) (any, error) {
	var v any
	err := yaml.Unmarshal(data, &v)
	return v, err
}

func (jsoncC) reference(data []byte) (any, error) {
	body := bytes.TrimPrefix(data, utf8BOM)
	if blankBytes(body) {
		return nil, nil
	}
	std, err := hujson.Standardize(slices.Clone(body)) // it works in place
	if err != nil {
		return nil, err
	}
	var v any
	dec := json.NewDecoder(bytes.NewReader(std))
	dec.UseNumber()
	return v, dec.Decode(&v)
}

func (yamlC) reference(data []byte) (any, error) { return yamlReference(data) }

// independentView decodes the original and the result with the codec's
// reference decoder; same says whether a pointer holds the same decoded value in
// both. A codec with no reference decoder says everything is the same. A decoder
// that fails on either is a failed check.
func independentView(c codec, before, after []byte) (same func(ptr string) bool, err error) {
	r, ok := c.(referenced)
	if !ok {
		return func(string) bool { return true }, nil
	}
	b, errB := r.reference(before)
	a, errA := r.reference(after)
	if errors.Is(errA, errNoReference) {
		return func(string) bool { return true }, nil
	}
	if errB != nil || errA != nil {
		return nil, fmt.Errorf("the reference decoder rejects the file: %v %v", errB, errA)
	}
	return func(ptr string) bool {
		bv, bok := refAt(b, ptr)
		av, aok := refAt(a, ptr)
		return bok == aok && reflect.DeepEqual(bv, av)
	}, nil
}

var errNoReference = errors.New("no reference decoder")

// refAt is the value at a pointer of a decoded document.
func refAt(doc any, ptr string) (any, bool) {
	for _, part := range ptrParts(ptr) {
		switch m := doc.(type) {
		case map[string]any:
			v, ok := m[part]
			if !ok {
				return nil, false
			}
			doc = v
		case map[any]any:
			found := false
			for k, v := range m {
				if fmt.Sprint(k) == part {
					doc, found = v, true
				}
			}
			if !found {
				return nil, false
			}
		default:
			return nil, false
		}
	}
	return doc, ptr != ""
}

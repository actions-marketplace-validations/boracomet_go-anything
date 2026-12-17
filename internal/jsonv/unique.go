package jsonv

import "errors"

// ErrDuplicateKey is returned by ParseUnique when any JSON object contains a repeated key,
// including keys that match after Unicode escape decoding.
var ErrDuplicateKey = errors.New("duplicate JSON key")

// ParseUnique reads exactly one JSON value from data and rejects any object with duplicate keys.
// Ported from rust-anything's src/replay_json.rs (MIT).
func ParseUnique(data []byte) (Value, error) {
	v, err := Parse(data)
	if err != nil {
		return Value{}, err
	}
	if err := checkUnique(v); err != nil {
		return Value{}, err
	}
	return v, nil
}

func checkUnique(v Value) error {
	switch v.kind {
	case Array:
		for _, item := range v.arr {
			if err := checkUnique(item); err != nil {
				return err
			}
		}
	case Object:
		seen := make(map[string]struct{}, len(v.obj))
		for _, m := range v.obj {
			if _, dup := seen[m.Key]; dup {
				return ErrDuplicateKey
			}
			seen[m.Key] = struct{}{}
			if err := checkUnique(m.Value); err != nil {
				return err
			}
		}
	}
	return nil
}

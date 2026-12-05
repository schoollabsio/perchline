package store

import "encoding/json"

func jsonMarshal(v any) ([]byte, error) { return json.Marshal(v) }

func jsonUnmarshal(data []byte, v any) error { return json.Unmarshal(data, v) }

// jsonUnmarshalStrict rejects trailing garbage so a corrupt JSON column
// surfaces as an error rather than silently truncating.
func jsonUnmarshalStrict(s string, v any) error {
	return json.Unmarshal([]byte(s), v)
}

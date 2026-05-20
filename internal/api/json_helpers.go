package httpapi

import (
	"encoding/json"
)

// jsonUnmarshal is a tiny indirection so call sites don't need to
// import encoding/json everywhere. Centralizing the import keeps the
// httpapi package import set legible.
func jsonUnmarshal(data []byte, v any) error { return json.Unmarshal(data, v) }

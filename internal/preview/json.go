package preview

import "encoding/json"

func parseSimple(raw []byte, dst any) error {
	return json.Unmarshal(raw, dst)
}

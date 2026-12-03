package json_test

import (
	"testing"

	jsondec "github.com/yankli0/mirolu/internal/decoders/json"
)

func TestJSONDecoder(t *testing.T) {
	dec := jsondec.New()

	var dst struct {
		Name string `json:"name"`
	}
	if err := dec.Decode(map[string]any{"name": "demo"}, &dst); err != nil || dst.Name != "demo" {
		t.Fatalf("Decode = (%+v, %v)", dst, err)
	}
	if err := dec.Decode(map[string]any{"unknown": 1}, &dst); err == nil {
		t.Fatal("expected error for unknown field")
	}
}

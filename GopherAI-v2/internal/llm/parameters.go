package llm

import (
	"github.com/eino-contrib/jsonschema"
	orderedmap "github.com/wk8/go-ordered-map/v2"
	"slices"
)

// CopyParameters detaches the object/array tree produced by Eino ParameterInfo.
// Order only property names and required sets, never enums, tool lists or values.
func CopyParameters(src *jsonschema.Schema, stable bool) *jsonschema.Schema {
	if src == nil {
		return nil
	}
	dst := *src
	dst.Enum = slices.Clone(src.Enum)
	dst.Required = slices.Clone(src.Required)
	if stable {
		slices.Sort(dst.Required)
	}
	dst.Items = CopyParameters(src.Items, stable)
	if src.Properties != nil {
		dst.Properties = orderedmap.New[string, *jsonschema.Schema]()
		keys := make([]string, 0, src.Properties.Len())
		for pair := src.Properties.Oldest(); pair != nil; pair = pair.Next() {
			keys = append(keys, pair.Key)
		}
		if stable {
			slices.Sort(keys)
		}
		for _, key := range keys {
			field, _ := src.Properties.Get(key)
			dst.Properties.Set(key, CopyParameters(field, stable))
		}
	}
	return &dst
}

// Copyright (c) 2017 Ivan Dubrov
// SPDX-License-Identifier: Apache-2.0
// SPDX-License-Identifier: MIT
//
// Translated from json-patch 4.2.0 src/lib.rs:666-683 (pub fn merge).

package tauriutils

// Merge patches doc in place according to RFC 7396 (JSON Merge Patch).
// Mirrors json_patch::merge exactly:
//   - if patch is not an object, doc is replaced with a deep clone of patch;
//   - if doc is not an object, doc is replaced with an empty object;
//   - for each (key, value) in patch: null removes key from doc, otherwise
//     recursively merges value into doc[key] (starting from null if absent).
func Merge(doc *any, patch any) {
	patchMap, ok := patch.(map[string]any)
	if !ok {
		*doc = cloneJSONValue(patch)
		return
	}
	docMap, ok := (*doc).(map[string]any)
	if !ok {
		docMap = make(map[string]any, len(patchMap))
		*doc = docMap
	}
	for k, v := range patchMap {
		if v == nil {
			delete(docMap, k)
		} else {
			cur, exists := docMap[k]
			if !exists {
				cur = nil
			}
			Merge(&cur, v)
			docMap[k] = cur
		}
	}
}

func cloneJSONValue(v any) any {
	switch x := v.(type) {
	case map[string]any:
		cp := make(map[string]any, len(x))
		for k, val := range x {
			cp[k] = cloneJSONValue(val)
		}
		return cp
	case []any:
		cp := make([]any, len(x))
		for i, val := range x {
			cp[i] = cloneJSONValue(val)
		}
		return cp
	default:
		return v
	}
}

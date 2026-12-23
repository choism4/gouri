// Copyright Ning Sun <sunng@about.me>
// SPDX-License-Identifier: MIT
//
// Translated from handlebars 6.3.0, src/helpers/helper_each.rs.

package handlebars

import (
	"io"
	"strconv"
)

func createBlock(value *PathAndValue) *BlockContext {
	blk := newBlockContext()
	if cp, ok := value.ContextPath(); ok {
		blk.basePath = append([]string(nil), cp...)
	} else {
		blk.setBaseValue(value.Value())
	}
	return blk
}

func updateBlockContext(blk *BlockContext, basePath []string, hasBasePath bool, relativePath string, isFirst bool, v Value) {
	if hasBasePath {
		if isFirst {
			next := make([]string, len(basePath)+1)
			copy(next, basePath)
			next[len(basePath)] = relativePath
			blk.basePath = next
		} else if len(blk.basePath) > 0 {
			blk.basePath[len(blk.basePath)-1] = relativePath
		}
	} else {
		blk.setBaseValue(v)
	}
}

func setBlockParam(blk *BlockContext, h *Helper, hasBasePath bool, k Value, v Value) {
	if bpVal, ok := h.BlockParamSingle(); ok {
		if hasBasePath {
			blk.setBlockParamPath(bpVal, nil)
		} else {
			blk.setBlockParamValue(bpVal, v)
		}
	} else if bpVal, bpKey, ok := h.BlockParamPair(); ok {
		if hasBasePath {
			blk.setBlockParamPath(bpVal, nil)
		} else {
			blk.setBlockParamValue(bpVal, v)
		}
		blk.setBlockParamValue(bpKey, k)
	}
}

// EachHelper mirrors handlebars::helpers::EACH_HELPER.
func EachHelper(h *Helper, r *Registry, ctx *Context, rc *RenderContext, out io.Writer) error {
	value := h.Param(0)
	if value == nil {
		return errParamNotFoundForIndex("each", 0)
	}
	tmpl := h.Template()
	if tmpl == nil {
		return nil
	}

	switch x := value.Value().(type) {
	case ArrayValue:
		if len(x) > 0 || h.Inverse() == nil {
			blk := createBlock(value)
			rc.pushBlock(blk)
			defer rc.popBlock()

			arrayPath, hasArrayPath := value.ContextPath()
			n := len(x)
			for i, v := range x {
				if cur := rc.block(); cur != nil {
					isFirst := i == 0
					isLast := i == n-1
					index := NumberValue{Raw: strconv.Itoa(i), F64: float64(i)}
					cur.setLocalVar("first", BoolValue(isFirst))
					cur.setLocalVar("last", BoolValue(isLast))
					cur.setLocalVar("index", index)

					updateBlockContext(cur, arrayPath, hasArrayPath, strconv.Itoa(i), isFirst, v)
					setBlockParam(cur, h, hasArrayPath, index, v)
				}
				if err := tmpl.render(r, ctx, rc, out); err != nil {
					return err
				}
			}
			return nil
		}
	case *ObjectValue:
		if x.Len() > 0 || h.Inverse() == nil {
			blk := createBlock(value)
			rc.pushBlock(blk)
			defer rc.popBlock()

			objPath, hasObjPath := value.ContextPath()
			n := x.Len()
			for i, entry := range x.Entries {
				if cur := rc.block(); cur != nil {
					isFirst := i == 0
					isLast := i == n-1
					key := StringValue(entry.Key)
					cur.setLocalVar("first", BoolValue(isFirst))
					cur.setLocalVar("last", BoolValue(isLast))
					cur.setLocalVar("key", key)
					cur.setLocalVar("index", NumberValue{Raw: strconv.Itoa(i), F64: float64(i)})

					updateBlockContext(cur, objPath, hasObjPath, entry.Key, isFirst, entry.Value)
					setBlockParam(cur, h, hasObjPath, key, entry.Value)
				}
				if err := tmpl.render(r, ctx, rc, out); err != nil {
					return err
				}
			}
			return nil
		}
	}

	if inv := h.Inverse(); inv != nil {
		return inv.render(r, ctx, rc, out)
	}
	if r.strictMode {
		rel := ""
		if value.HasRelPath {
			rel = value.RelativePath
		}
		return errStrict(rel)
	}
	return nil
}

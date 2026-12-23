// Copyright Ning Sun <sunng@about.me>
// SPDX-License-Identifier: MIT
//
// Translated from handlebars 6.3.0, src/context.rs and src/block.rs (subset used
// by helper_if and helper_each).

package handlebars

import "strconv"

// BlockContext mirrors handlebars::block::BlockContext.
type BlockContext struct {
	basePath     []string
	hasBaseValue bool
	baseValue    Value
	localVars    map[string]Value
	blockParams  map[string]blockParamHolder
}

type blockParamHolder struct {
	isPath bool
	path   []string
	value  Value
}

func newBlockContext() *BlockContext {
	return &BlockContext{
		localVars: make(map[string]Value),
	}
}

func (b *BlockContext) setLocalVar(name string, v Value) {
	if b.localVars == nil {
		b.localVars = make(map[string]Value)
	}
	b.localVars[name] = v
}

func (b *BlockContext) getLocalVar(name string) (Value, bool) {
	if b == nil || b.localVars == nil {
		return nil, false
	}
	v, ok := b.localVars[name]
	return v, ok
}

func (b *BlockContext) setBaseValue(v Value) {
	b.hasBaseValue = true
	b.baseValue = v
}

func (b *BlockContext) setBlockParamPath(name string, path []string) {
	if b.blockParams == nil {
		b.blockParams = make(map[string]blockParamHolder)
	}
	b.blockParams[name] = blockParamHolder{isPath: true, path: path}
}

func (b *BlockContext) setBlockParamValue(name string, val Value) {
	if b.blockParams == nil {
		b.blockParams = make(map[string]blockParamHolder)
	}
	b.blockParams[name] = blockParamHolder{isPath: false, value: val}
}

// Context mirrors handlebars::Context.
type Context struct {
	data Value
}

// NewContext creates a Context wrapping data converted via ToJSON.
func NewContext(data any) *Context {
	return &Context{data: ToJSON(data)}
}

// Data returns the wrapped JSON value.
func (c *Context) Data() Value {
	return c.data
}

func getInBlockParams(blocks []*BlockContext, name string) (blockParamHolder, []string, bool) {
	for _, bc := range blocks {
		if bc.blockParams != nil {
			if h, ok := bc.blockParams[name]; ok {
				return h, bc.basePath, true
			}
		}
	}
	return blockParamHolder{}, nil, false
}

func getData(d Value, has bool, p string) (Value, bool, error) {
	if !has || d == nil {
		return nil, false, nil
	}
	switch x := d.(type) {
	case ArrayValue:
		idx, err := strconv.Atoi(p)
		if err != nil || idx < 0 {
			return nil, false, &RenderError{
				Kind:    ErrInvalidJSONIndex,
				Message: "Cannot access array/vector with string index, " + p,
			}
		}
		if idx >= len(x) {
			return nil, false, nil
		}
		return x[idx], true, nil
	case *ObjectValue:
		v, ok := x.Get(p)
		return v, ok, nil
	default:
		return nil, false, nil
	}
}

func (c *Context) navigate(relativePath []PathSeg, blocks []*BlockContext) (ScopedValue, error) {
	depth := 0
	fromRoot := false
	hasBlockParam := false
	var bpHolder blockParamHolder
	var bpBasePath []string

	for _, seg := range relativePath {
		if seg.Kind == PathSegNamed {
			if h, base, ok := getInBlockParams(blocks, seg.Name); ok {
				hasBlockParam = true
				bpHolder = h
				bpBasePath = base
			}
			break
		}
		if seg.Kind == PathSegRoot {
			fromRoot = true
			break
		}
		if seg.Kind == PathSegUp {
			depth++
			continue
		}
		break
	}

	var pathStack []string
	if hasBlockParam {
		if !bpHolder.isPath {
			rest := relativePath[depth+1:]
			pathStack = mergeJSONPath(pathStack, rest)
			ptr := bpHolder.value
			has := true
			var err error
			for _, p := range pathStack {
				ptr, has, err = getData(ptr, has, p)
				if err != nil {
					return ScopedValue{}, err
				}
			}
			if !has {
				return ScopedValue{Kind: ScopedMissing}, nil
			}
			return ScopedValue{Kind: ScopedDerived, Val: ptr}, nil
		}
		pathStack = append(pathStack, bpBasePath...)
		pathStack = append(pathStack, bpHolder.path...)
		pathStack = mergeJSONPath(pathStack, relativePath[depth+1:])
		return c.walkAbsolute(pathStack)
	}

	if depth > 0 {
		var blk *BlockContext
		if depth < len(blocks) {
			blk = blocks[depth]
		} else if len(blocks) > 0 {
			blk = blocks[0]
		}
		if blk != nil && blk.hasBaseValue {
			pathStack = mergeJSONPath(pathStack, relativePath)
			ptr := blk.baseValue
			has := true
			var err error
			for _, p := range pathStack {
				ptr, has, err = getData(ptr, has, p)
				if err != nil {
					return ScopedValue{}, err
				}
			}
			if !has {
				return ScopedValue{Kind: ScopedMissing}, nil
			}
			return ScopedValue{Kind: ScopedDerived, Val: ptr}, nil
		}
		if blk != nil {
			pathStack = append(pathStack, blk.basePath...)
		}
		pathStack = mergeJSONPath(pathStack, relativePath)
		return c.walkAbsolute(pathStack)
	}

	if fromRoot {
		pathStack = mergeJSONPath(pathStack, relativePath)
		return c.walkAbsolute(pathStack)
	}

	if len(blocks) > 0 && blocks[0].hasBaseValue {
		pathStack = mergeJSONPath(pathStack, relativePath)
		ptr := blocks[0].baseValue
		has := true
		var err error
		for _, p := range pathStack {
			ptr, has, err = getData(ptr, has, p)
			if err != nil {
				return ScopedValue{}, err
			}
		}
		if !has {
			return ScopedValue{Kind: ScopedMissing}, nil
		}
		return ScopedValue{Kind: ScopedDerived, Val: ptr}, nil
	}

	if len(blocks) > 0 {
		pathStack = append(pathStack, blocks[0].basePath...)
	}
	pathStack = mergeJSONPath(pathStack, relativePath)
	return c.walkAbsolute(pathStack)
}

func (c *Context) walkAbsolute(paths []string) (ScopedValue, error) {
	ptr := c.data
	has := true
	var err error
	for _, p := range paths {
		ptr, has, err = getData(ptr, has, p)
		if err != nil {
			return ScopedValue{}, err
		}
	}
	if !has {
		return ScopedValue{Kind: ScopedMissing}, nil
	}
	return ScopedValue{Kind: ScopedContext, Val: ptr, ContextPath: paths}, nil
}

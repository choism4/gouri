package migrate

import (
	"encoding/json"
	"slices"
	"strconv"

	"github.com/choism4/gouri/internal/port/serdejson"
	"github.com/choism4/gouri/internal/port/tauriutils"
)

// The typed translation uses ordinary maps. Only a project using
// preserve_order on both sides of generate_context! needs the order of
// the original fields below each plugin name.
func (c translateContext) pluginKeyOrder(cargo cargoDefaults) (*tauriutils.PluginKeyOrder, error) {
	on := cargo.tauriFeatures != nil && cargo.tauriFeatures.JSONConfigOrder
	for _, target := range cargo.tauriTargets {
		on = on || target.Features.JSONConfigOrder
	}
	if !on {
		return nil, nil
	}
	base, err := c.baseConfig.pluginValues()
	if err != nil {
		return nil, err
	}
	for _, layer := range []*tauriConfigFile{c.overlayConfig, c.cliConfig} {
		if layer == nil {
			continue
		}
		if v, present := layer.Value["plugins"]; present && v == nil {
			base = nil
			continue
		}
		patch, err := layer.pluginValues()
		if err != nil {
			return nil, err
		}
		if patch != nil {
			base = mergeOrderedObject(base, patch, false)
		}
	}
	if base == nil {
		return nil, nil
	}
	// PluginConfig itself serializes through a BTreeMap. Only its
	// serde_json::Value entries use the selected feature.
	return pluginKeyOrder(base, true), nil
}

func (f *tauriConfigFile) pluginValues() (*serdejson.Object, error) {
	if f == nil || f.Value["plugins"] == nil {
		return nil, nil
	}
	var root any
	var err error
	if json.Valid(f.source) {
		root, err = serdejson.Parse(f.source)
	} else {
		root, err = tauriutils.ParseJSON5Raw(string(f.source))
	}
	if err != nil {
		return nil, err
	}
	root, _ = serdejson.NormalizeValue(root, true)
	if obj, ok := root.(*serdejson.Object); ok {
		for _, p := range obj.Pairs {
			if p.Key == "plugins" {
				plugins, _ := p.Val.(*serdejson.Object)
				return plugins, nil
			}
		}
	}
	return nil, nil
}

// The source trees are private to this operation. json_patch::merge
// overwrites existing entries in place. serde_json::Map::remove swaps
// the last entry into the removed slot when preserve_order is enabled.
func mergeOrderedObject(base, patch *serdejson.Object, keepNull bool) *serdejson.Object {
	if base == nil {
		base = &serdejson.Object{}
	}
	index := make(map[string]int, len(base.Pairs))
	for i, p := range base.Pairs {
		index[p.Key] = i
	}
	for _, p := range patch.Pairs {
		i, ok := index[p.Key]
		if p.Val == nil && !keepNull {
			if ok {
				last := len(base.Pairs) - 1
				base.Pairs[i] = base.Pairs[last]
				index[base.Pairs[i].Key] = i
				delete(index, p.Key)
				base.Pairs = base.Pairs[:last]
			}
			continue
		}
		if !ok {
			i = len(base.Pairs)
			index[p.Key] = i
			base.Pairs = append(base.Pairs, serdejson.Pair{Key: p.Key})
		}
		dst := &base.Pairs[i]
		if sub, ok := p.Val.(*serdejson.Object); ok {
			current, _ := dst.Val.(*serdejson.Object)
			dst.Val = mergeOrderedObject(current, sub, keepNull)
		} else {
			dst.Val = p.Val
		}
	}
	return base
}

func pluginKeyOrder(value any, root bool) *tauriutils.PluginKeyOrder {
	var out tauriutils.PluginKeyOrder
	add := func(k string, v any) {
		if child := pluginKeyOrder(v, false); child != nil {
			if out.Children == nil {
				out.Children = map[string]*tauriutils.PluginKeyOrder{}
			}
			out.Children[k] = child
		}
	}
	switch obj := value.(type) {
	case *serdejson.Object:
		var keys []string
		for _, p := range obj.Pairs {
			if !root {
				keys = append(keys, p.Key)
			}
			add(p.Key, p.Val)
		}
		if !slices.IsSorted(keys) {
			out.Keys = keys
		}
	case []any:
		for i, v := range obj {
			add(strconv.Itoa(i), v)
		}
	}
	if out.Keys == nil && out.Children == nil {
		return nil
	}
	return &out
}

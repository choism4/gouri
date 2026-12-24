// SPDX-License-Identifier: Apache-2.0 OR MIT

package mobilecli

import (
	"encoding/json"
	"errors"
	"path/filepath"

	"github.com/choism4/gouri/internal/port/tauricli/mobile/android"
	"github.com/choism4/gouri/internal/port/tauricli/mobile/ios"
	"github.com/choism4/gouri/internal/port/tauriutils"
)

type bundleResources struct {
	list []string
	m    map[string]string
}

func parseBundleResources(raw json.RawMessage) (*bundleResources, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}
	var out bundleResources
	if err := json.Unmarshal(raw, &out.list); err == nil {
		return &out, nil
	}
	if err := json.Unmarshal(raw, &out.m); err == nil {
		return &out, nil
	}
	return nil, errors.New("bundle.resources must be an array of paths or an object mapping source paths to target paths")
}

func (r *bundleResources) toAndroid() *android.BundleResources {
	if r == nil {
		return nil
	}
	return &android.BundleResources{List: r.list, Map: r.m}
}

func (r *bundleResources) toIOS() *ios.BundleResources {
	if r == nil {
		return nil
	}
	return &ios.BundleResources{List: r.list, Map: r.m}
}

func resolveResourcePaths(root string, list []string, m map[string]string) ([]tauriutils.Resource, error) {
	var rp *tauriutils.ResourcePaths
	switch {
	case len(m) > 0:
		resolved := make(map[string]string, len(m))
		for k, v := range m {
			if !filepath.IsAbs(k) {
				k = filepath.Join(root, k)
			}
			resolved[k] = v
		}
		rp = tauriutils.NewResourcePathsFromMap(resolved, true)
	case len(list) > 0:
		resolved := make([]string, len(list))
		for i, p := range list {
			if !filepath.IsAbs(p) {
				p = filepath.Join(root, p)
			}
			resolved[i] = p
		}
		rp = tauriutils.NewResourcePaths(resolved, true)
	default:
		return nil, nil
	}
	res, errs := rp.Collect()
	if len(errs) > 0 {
		return nil, errors.Join(errs...)
	}
	return res, nil
}

// tauriResourceResolver implements android.ResourceResolver using the ported
// tauriutils.ResourcePaths implementation.
type tauriResourceResolver struct{}

func (tauriResourceResolver) Resolve(root string, resources *android.BundleResources) ([]android.ResourceEntry, error) {
	if resources == nil {
		return nil, nil
	}
	items, err := resolveResourcePaths(root, resources.List, resources.Map)
	if err != nil {
		return nil, err
	}
	out := make([]android.ResourceEntry, len(items))
	for i, it := range items {
		out[i] = android.ResourceEntry{Src: it.Path, Target: filepath.ToSlash(it.Target)}
	}
	return out, nil
}

func resolveIOSResources(root string, resources *ios.BundleResources) ([]ios.ResourceEntry, error) {
	if resources == nil {
		return nil, nil
	}
	items, err := resolveResourcePaths(root, resources.List, resources.Map)
	if err != nil {
		return nil, err
	}
	out := make([]ios.ResourceEntry, len(items))
	for i, it := range items {
		out[i] = ios.ResourceEntry{SourcePath: it.Path, TargetRel: it.Target}
	}
	return out, nil
}

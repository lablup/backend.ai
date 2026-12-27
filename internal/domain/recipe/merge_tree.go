package recipe

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"maps"
	"slices"
)

// tree is a JSON object of settings, so that one rule merges and compares every kind. Its values
// come from Marshal, so reading them cannot fail.
type tree map[string]jsontext.Value

func readTree(v jsontext.Value) tree {
	out := tree{}
	if v.Kind() == '{' {
		_ = json.Unmarshal(v, &out)
	}
	return out
}

func readList(v jsontext.Value) []tree {
	var out []tree
	if v.Kind() == '[' {
		_ = json.Unmarshal(v, &out)
	}
	return out
}

func (t tree) raw() jsontext.Value {
	raw, _ := json.Marshal(t, json.Deterministic(true))
	return raw
}

func listRaw(items []tree) jsontext.Value {
	if items == nil {
		items = []tree{}
	}
	raw, _ := json.Marshal(items, json.Deterministic(true))
	return raw
}

func (t tree) object(key string) tree       { return readTree(t[key]) }
func (t tree) list(key string) []tree       { return readList(t[key]) }
func (t tree) set(key string, v tree)       { t[key] = v.raw() }
func (t tree) setList(key string, v []tree) { t[key] = listRaw(v) }
func (t tree) setText(key, v string)        { t[key], _ = jsontext.AppendQuote(nil, v) }

func (t tree) text(key string) string {
	var out string
	_ = json.Unmarshal(t[key], &out)
	return out
}

func findItem(items []tree, key, value string) (tree, bool) {
	i := slices.IndexFunc(items, func(item tree) bool { return item.text(key) == value })
	if i < 0 {
		return tree{}, false
	}
	return items[i], true
}

// upsert lays the fields of item over the one of the same key, or adds it.
func upsert(items []tree, key string, item tree) []tree {
	i := slices.IndexFunc(items, func(o tree) bool { return item[key] != nil && o.text(key) == item.text(key) })
	if i < 0 {
		return append(items, item)
	}
	maps.Copy(items[i], item)
	return items
}

// overlay returns high laid over low.
func overlay(low, high tree) tree {
	out := maps.Clone(low)
	for key, v := range high {
		old, ok := out[key]
		if !ok {
			out[key] = v
			continue
		}
		switch key {
		case "environ", "mounts":
			if v.Kind() == '{' {
				object := readTree(old)
				maps.Copy(object, readTree(v))
				out.set(key, object)
				continue
			}
			items, by := readList(old), "mountDestination"
			if key == "environ" {
				by = "key"
			}
			for _, item := range readList(v) {
				items = upsert(items, by, item)
			}
			out.setList(key, items)
		case "resourceOpts":
			object := readTree(old)
			maps.Copy(object, readTree(v))
			out.set(key, object)
		case "initialRevision", "healthCheck", "metricsEndpoint", "modelMountConfig", "batch", "interpolation":
			out.set(key, overlay(readTree(old), readTree(v)))
		default:
			out[key] = v
		}
	}
	return out
}

// groupValues are the top level values of a session that a kernel group also takes, beside
// those kernel groups replace.
func groupValues(t tree) tree {
	out := tree{}
	for _, key := range []string{"shmem", "environ", "mounts", "preopenPorts", "bootstrapScript"} {
		if v, ok := t[key]; ok {
			out[key] = v
		}
	}
	return out
}

// stacked is the merge of layers. views[i][g] is what layer i writes for kernel group g, or for
// the top level when there are no groups.
type stacked struct {
	tree  tree
	views [][]tree
}

// mergeLayers lays each layer over the ones before it.
func mergeLayers(layers []tree) (stacked, error) {
	out := tree{}
	winner := -1
	for i, layer := range layers {
		if _, ok := layer["kernelGroups"]; ok {
			winner = i
			for _, key := range []string{"clusterSize", "imageId", "resources"} {
				delete(out, key)
			}
		} else if winner >= 0 {
			if layer["clusterSize"] != nil || layer["imageId"] != nil || len(layer.list("resources")) > 0 {
				return stacked{}, invalid("kernelGroups are given below: write kernelGroups, not clusterSize, imageId or resources")
			}
		}
		if s, ok := layer["strategy"]; ok && string(s) != string(out["strategy"]) {
			delete(out, "strategySettings")
		}
		if layer["sessionType"] != nil && layer.text("sessionType") != "BATCH" {
			delete(out, "batch")
		}
		out = overlay(out, layer)
	}
	views := make([][]tree, len(layers))
	if winner < 0 {
		for i, layer := range layers {
			views[i] = []tree{layer}
		}
		return stacked{tree: out, views: views}, nil
	}
	below, above := tree{}, tree{}
	for i, layer := range layers {
		if i <= winner {
			below = overlay(below, groupValues(layer))
		} else {
			above = overlay(above, groupValues(layer))
		}
	}
	groups := layers[winner].list("kernelGroups")
	for g, group := range groups {
		for i, layer := range layers {
			view := groupValues(layer)
			if i == winner {
				view = overlay(view, group)
			}
			views[i] = append(views[i], view)
		}
		groups[g] = overlay(overlay(below, group), above)
	}
	for key := range groupValues(out) {
		delete(out, key)
	}
	out.setList("kernelGroups", groups)
	return stacked{tree: out, views: views}, nil
}

// written reports whether the holder has a value at the target. A request that writes
// presetValues replaces a preset that was deleted.
func (t target) written(holder tree) bool {
	if p := t.input.Target.RuntimeVariantPresetID; p != nil {
		if _, ok := p.ID(); !ok {
			return holder["presetValues"] != nil
		}
	}
	_, ok := t.read(holder)
	return ok
}

// read returns the text at the target in the holder.
func (t target) read(holder tree) (string, bool) {
	var (
		item tree
		key  string
	)
	switch to := t.input.Target; {
	case t.model:
		item, key = holder.object("modelMountConfig"), "vfolderId"
	case to.MountDestination != nil:
		item, _ = findItem(holder.list("mounts"), "mountDestination", *to.MountDestination)
		key = "vfolderId"
	case to.Environ != nil && holder["environ"].Kind() == '{':
		item, key = holder.object("environ"), *to.Environ
	case to.Environ != nil:
		item, _ = findItem(holder.list("environ"), "key", *to.Environ)
		key = "value"
	default:
		id, _ := to.RuntimeVariantPresetID.ID()
		item, _ = findItem(holder.list("presetValues"), "runtimeVariantPresetId", id.String())
		key = "value"
	}
	_, ok := item[key]
	return item.text(key), ok
}

// put writes the value at the target in the holder.
func (t target) put(holder tree, value string) {
	item := tree{}
	switch to := t.input.Target; {
	case t.model:
		item = holder.object("modelMountConfig")
		item.setText("vfolderId", value)
		holder.set("modelMountConfig", item)
	case to.MountDestination != nil:
		item.setText("mountDestination", *to.MountDestination)
		item.setText("vfolderId", value)
		holder.setList("mounts", upsert(holder.list("mounts"), "mountDestination", item))
	case to.Environ != nil && t.session:
		item.setText("key", *to.Environ)
		item.setText("value", value)
		holder.setList("environ", upsert(holder.list("environ"), "key", item))
	case to.Environ != nil:
		item = holder.object("environ")
		item.setText(*to.Environ, value)
		holder.set("environ", item)
	default:
		item["runtimeVariantPresetId"] = jsontext.Value("null")
		if id, ok := to.RuntimeVariantPresetID.ID(); ok {
			item.setText("runtimeVariantPresetId", id.String())
		}
		item.setText("value", value)
		holder.setList("presetValues", upsert(holder.list("presetValues"), "runtimeVariantPresetId", item))
	}
}

// changedFields names the values of the request that differ from those of the recipe.
func changedFields(recipe, request tree) []string {
	var out []string
	if groups := recipe.list("kernelGroups"); groups != nil && request["kernelGroups"] == nil {
		top := maps.Clone(request)
		for key := range groupValues(request) {
			delete(top, key)
		}
		out = changes("", recipe, top)
		for _, g := range groups {
			out = append(out, changes("", g, groupValues(request))...)
		}
		slices.Sort(out)
		return slices.Compact(out)
	}
	return changes("", recipe, request)
}

func same(a, b jsontext.Value) bool {
	x, y := a.Clone(), b.Clone()
	return x.Canonicalize() == nil && y.Canonicalize() == nil && string(x) == string(y)
}

func changes(path string, recipe, request tree) []string {
	var out []string
	for _, key := range slices.Sorted(maps.Keys(request)) {
		v, old, name := request[key], recipe[key], path+key
		switch key {
		case "environ", "resourceOpts", "mounts":
			switch {
			case v.Kind() == '{':
				out = append(out, changes(name+".", readTree(old), readTree(v))...)
			default:
				by := "mountDestination"
				if key == "environ" {
					by = "key"
				}
				for _, item := range readList(v) {
					before, ok := findItem(readList(old), by, item.text(by))
					switch {
					case item[by] == nil:
						out = append(out, name)
					case !ok || len(changes("", before, item)) > 0:
						out = append(out, name+"."+item.text(by))
					}
				}
			}
		case "initialRevision", "healthCheck", "metricsEndpoint", "modelMountConfig", "batch", "interpolation":
			out = append(out, changes(name+".", readTree(old), readTree(v))...)
		default:
			if !same(old, v) {
				out = append(out, name)
			}
		}
	}
	return out
}

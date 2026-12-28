package recipe

import (
	"bytes"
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
	// An item with an empty key, as a mount with an empty destination, is one of its own.
	i := slices.IndexFunc(items, func(o tree) bool { return item.text(key) != "" && o.text(key) == item.text(key) })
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
			if layer["clusterSize"] != nil || layer["imageId"] != nil || layer["resources"] != nil {
				return stacked{}, invalid("kernelGroups are given below: write kernelGroups, not clusterSize, imageId or resources")
			}
		}
		if s, old := layer["strategy"], out["strategy"]; s != nil && old != nil && !same(s, old) {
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
	if err := chooseDevice(out, groups); err != nil {
		return stacked{}, err
	}
	out.setList("kernelGroups", groups)
	return stacked{tree: out, views: views}, nil
}

// chooseDevice moves the device model of the top level to the groups that request a GPU: the
// devices of a session are of one model.
func chooseDevice(top tree, groups []tree) error {
	device := top["deviceModelId"]
	if device == nil {
		return nil
	}
	delete(top, "deviceModelId")
	chosen := false
	for _, group := range groups {
		asks := slices.ContainsFunc(group.list("resources"), func(s tree) bool {
			name := s.text("slotName")
			return (name == slotCudaMem || name == slotCudaShares || name == slotCudaDevice) && s.text("quantity") != "0"
		})
		if asks {
			group["deviceModelId"], chosen = device, true
		}
	}
	if !chosen {
		return invalid("deviceModelId needs a kernel group that requests a GPU")
	}
	return nil
}

// written reports whether the holder has a value at the target.
func (t target) written(holder tree) bool {
	_, ok := t.read(holder)
	return ok
}

// requested reports whether the request gives the value at the target. A request that writes
// presetValues replaces a preset that was deleted, which it cannot name.
func (t target) requested(holder tree) bool {
	if p := t.input.Target.RuntimeVariantPresetID; p != nil {
		if _, ok := p.ID(); !ok {
			return holder["presetValues"] != nil
		}
	}
	return t.written(holder)
}

// needed reports whether the create needs a value at the target of a revision that has none:
// the model folder, or the value of a preset value.
func (t target) needed(revision tree) bool {
	if t.model {
		return true
	}
	p := t.input.Target.RuntimeVariantPresetID
	if p == nil {
		return false
	}
	id, ok := p.ID()
	if !ok {
		return false
	}
	_, listed := findItem(revision.list("presetValues"), "runtimeVariantPresetId", id.String())
	return listed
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

// changedFields names the values the request writes that differ from those of the recipe.
// recipe is the merge of the recipe alone and merged the one with the request, both written in
// one form. The device model is that of the chosen combination, not a change.
func changedFields(recipe, merged, request tree) []string {
	top := maps.Clone(request)
	delete(top, "deviceModelId")
	delete(top, "kernelGroups")
	groups, after := recipe.list("kernelGroups"), merged.list("kernelGroups")
	if after == nil {
		return changes("", recipe, project(merged, top))
	}
	var out []string
	if groups == nil {
		out = append(changes("", recipe, project(merged, top)), "kernelGroups")
	} else {
		for key := range groupValues(top) {
			delete(top, key)
		}
		out = append(changes("", recipe, project(merged, top)), groupChanges(groups, after, groupValues(request))...)
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// groupChanges compares the kernel groups of the two merges by role. A difference is named by
// the top level value of the request that writes it when the group ends with that value, else
// kernelGroups.
func groupChanges(before, after []tree, top tree) []string {
	var out []string
	written := changes("", tree{}, top)
	if len(before) != len(after) {
		out = append(out, "kernelGroups")
	}
	for _, group := range after {
		delete(group, "deviceModelId")
		old, ok := findItem(before, "role", group.text("role"))
		if !ok {
			out = append(out, "kernelGroups")
			continue
		}
		for _, path := range append(changes("", old, group), changes("", group, old)...) {
			if !slices.Contains(written, path) || slices.Contains(changes("", group, top), path) {
				path = "kernelGroups"
			}
			out = append(out, path)
		}
	}
	return out
}

// project returns what merged holds at the places request writes.
func project(merged, request tree) tree {
	out := tree{}
	for key, v := range request {
		final, ok := merged[key]
		if !ok {
			final = v
		}
		switch key {
		case "deviceModelId":
			continue
		case "environ", "resourceOpts", "mounts":
			if v.Kind() == '{' {
				out.set(key, project(readTree(final), readTree(v)))
				continue
			}
			by := "mountDestination"
			if key == "environ" {
				by = "key"
			}
			items := readList(v)
			for i, item := range items {
				if found, ok := findItem(readList(final), by, item.text(by)); ok && item.text(by) != "" {
					items[i] = found
				}
			}
			out.setList(key, items)
		case "initialRevision", "healthCheck", "metricsEndpoint", "modelMountConfig", "batch", "interpolation":
			out.set(key, project(readTree(final), readTree(v)))
		default:
			out[key] = final
		}
	}
	return out
}

func same(a, b jsontext.Value) bool {
	x, errX := comparedValue(a)
	y, errY := comparedValue(b)
	return errX == nil && errY == nil && bytes.Equal(x, y)
}

func changes(path string, recipe, written tree) []string {
	var out []string
	for _, key := range slices.Sorted(maps.Keys(written)) {
		v, old, name := written[key], recipe[key], path+key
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
					case item.text(by) == "":
						// An item without a key is one of its own: it is compared as a whole.
						if !slices.ContainsFunc(readList(old), func(o tree) bool { return same(o.raw(), item.raw()) }) {
							out = append(out, name)
						}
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

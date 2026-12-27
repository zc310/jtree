package jtree

// Pick returns an independent object containing only the specified top-level
// keys. Keys are literal, as in [Value.Lookup]. Missing keys are ignored.
func (v *Value) Pick(keys ...string) (*Value, error) {
	if err := v.require(KindObject); err != nil {
		return nil, err
	}
	out := NewObject()
	obj := out.data.(map[string]*Value)
	c := treeCloner{seen: map[*Value]*Value{v: out}}
	for _, key := range keys {
		if child, ok := v.lookup(key); ok {
			obj[key] = c.copy(child)
		}
	}
	return out, nil
}

// Omit returns an independent object without the specified top-level keys.
// As with [Value.Pick], keys are literal and missing keys are ignored.
func (v *Value) Omit(keys ...string) (*Value, error) {
	if err := v.require(KindObject); err != nil {
		return nil, err
	}
	if len(keys) == 0 {
		return v.Clone(), nil
	}
	exclude := make(map[string]struct{}, len(keys))
	for _, key := range keys {
		exclude[key] = struct{}{}
	}
	out := NewObject()
	obj := out.data.(map[string]*Value)
	c := treeCloner{seen: map[*Value]*Value{v: out}}
	add := func(key string, child *Value) {
		if _, skip := exclude[key]; !skip {
			obj[cloneText(v, key, &c.text)] = c.copy(child)
		}
	}
	if f, ok := v.data.(*fields); ok {
		for _, entry := range *f {
			add(entry.key, entry.value)
		}
	} else {
		for key, child := range v.data.(map[string]*Value) {
			add(key, child)
		}
	}
	return out, nil
}

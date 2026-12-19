package jtree

// Merge combines value with v. Objects are merged recursively; all other
// values, including arrays and null, replace the corresponding destination.
// The supplied value is copied, so subsequent changes to it do not affect v.
//
// A conversion error or a cycle in value leaves v unchanged. As with Set,
// side effects of a custom json.Marshaler are the caller's responsibility.
func (v *Value) Merge(value any) error {
	if v == nil {
		return ErrNilValue
	}
	source, err := New(value)
	if err != nil {
		return err
	}
	if err := validateMergeSource(source, make(map[*Value]bool)); err != nil {
		return err
	}
	if v.kind != KindObject || source.kind != KindObject {
		*v = *source
		return nil
	}
	mergeObjects(v, source)
	return nil
}

// validateMergeSource detects cycles before modifying the destination. A
// completed node remains in the map so shared subtrees are visited only once.
func validateMergeSource(v *Value, visited map[*Value]bool) error {
	if v == nil || (v.kind != KindObject && v.kind != KindArray) {
		return nil
	}
	if active, ok := visited[v]; ok {
		if active {
			return ErrCycle
		}
		return nil
	}
	visited[v] = true
	if v.kind == KindArray {
		for _, child := range v.data.([]*Value) {
			if err := validateMergeSource(child, visited); err != nil {
				return err
			}
		}
	} else if f, ok := v.data.(*fields); ok {
		for _, entry := range *f {
			if err := validateMergeSource(entry.value, visited); err != nil {
				return err
			}
		}
	} else {
		for _, child := range v.data.(map[string]*Value) {
			if err := validateMergeSource(child, visited); err != nil {
				return err
			}
		}
	}
	visited[v] = false
	return nil
}

func mergeObjects(dst, source *Value) {
	if f, ok := source.data.(*fields); ok {
		for _, entry := range *f {
			mergeObjectField(dst, entry.key, entry.value)
		}
		return
	}
	for key, child := range source.data.(map[string]*Value) {
		mergeObjectField(dst, key, child)
	}
}

func mergeObjectField(dst *Value, key string, source *Value) {
	current, found := dst.lookup(key)
	if found && current != nil && source != nil && current.kind == KindObject && source.kind == KindObject {
		mergeObjects(current, source)
		return
	}
	dst.mutableObject()[key] = source
}

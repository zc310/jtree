package jtree

// Patch is an immutable RFC 6902 operation list. It can be applied to
// independent documents concurrently. The zero value is an empty patch.
type Patch struct {
	ops []patchOperation
}

// CompilePatch validates the operation array and compiles its JSON Pointers.
// Document-dependent checks, including array indexes and test operations,
// run on each application. The compiled patch may retain text.
func CompilePatch(text string) (Patch, error) {
	var p Patch
	err := decodePatch(text, func(op patchOperation) error {
		p.ops = append(p.ops, op)
		return nil
	})
	if err != nil {
		return Patch{}, err
	}
	return p, nil
}

// CompilePatchBytes is like [CompilePatch]. It does not retain data.
func CompilePatchBytes(data []byte) (Patch, error) {
	return CompilePatch(string(data))
}

// Apply returns compact JSON or an empty string on error, like [ApplyPatch].
func (p Patch) Apply(text string) (string, error) {
	out, err := p.applyJSON(text)
	return string(out), err
}

// ApplyBytes returns independent JSON bytes or nil on error.
func (p Patch) ApplyBytes(data []byte) ([]byte, error) {
	return p.applyJSON(string(data))
}

func (p Patch) applyJSON(text string) ([]byte, error) {
	v, err := Parse(text)
	if err != nil {
		return nil, err
	}
	if err := p.run(v); err != nil {
		return nil, err
	}
	return v.MarshalTo(nil)
}

// ApplyTo applies p atomically to v, like [Value.ApplyPatch]. Reacquire
// child pointers after success. Concurrent mutation of v is not safe.
func (p Patch) ApplyTo(v *Value) error {
	return applyPatchTree(v, p.run)
}

func (p Patch) run(root *Value) error {
	budget := patchCopyBudget
	for i, op := range p.ops {
		// Later operations may edit the inserted subtree. Only the local
		// operation copy may point at mutable data belonging to this run.
		if op.op == "add" || op.op == "replace" {
			op.value = op.value.Clone()
		}
		if err := op.apply(root, &budget); err != nil {
			return op.wrapError(i, err)
		}
	}
	return nil
}

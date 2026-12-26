package lang

// Env represents a lexically scoped variable frame with an optional parent link.
type Env struct {
	parent *Env
	values map[string]Value
	sealed bool
}

// NewEnv creates an empty lexical environment chained to parent (nil for root).
func NewEnv(parent *Env) *Env {
	return &Env{
		parent: parent,
		values: make(map[string]Value),
	}
}

// Seal marks e as read-only so it can be shared safely across concurrent goroutines
// via Fork(). Once sealed, Define is a no-op and TryDefine returns an EvalError.
func (e *Env) Seal() *Env {
	if e != nil {
		e.sealed = true
	}
	return e
}

// IsSealed reports whether e has been sealed against further mutations.
func (e *Env) IsSealed() bool {
	return e != nil && e.sealed
}

// Fork creates a fresh mutable child frame chained to e without copying e's bindings.
// Calling Fork on a sealed base environment is safe for concurrent use.
func (e *Env) Fork() *Env {
	return NewEnv(e)
}

// Define binds name to val in the current environment frame.
// If e is sealed, Define is a no-op to preserve immutability; use TryDefine to receive an error.
func (e *Env) Define(name string, val Value) {
	if e == nil || e.sealed {
		return
	}
	e.values[name] = val
}

// TryDefine binds name to val in the current environment frame, returning an EvalError if e is sealed.
func (e *Env) TryDefine(name string, val Value) error {
	if e == nil {
		return evalErrorf("cannot define %q in nil environment", name)
	}
	if e.sealed {
		return evalErrorf("cannot define %q in sealed environment (call env.Fork() first)", name)
	}
	e.values[name] = val
	return nil
}

// Get looks up name starting in e and walking outward through lexical parents.
func (e *Env) Get(name string) (Value, bool) {
	for cur := e; cur != nil; cur = cur.parent {
		if val, ok := cur.values[name]; ok {
			return val, true
		}
	}
	return nil, false
}

// Parent returns the enclosing lexical environment, or nil if e is the root frame.
func (e *Env) Parent() *Env {
	return e.parent
}

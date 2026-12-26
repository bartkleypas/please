package lang

// Env represents a lexically scoped variable frame with an optional parent link.
type Env struct {
	parent *Env
	values map[string]Value
}

// NewEnv creates an empty lexical environment chained to parent (nil for root).
func NewEnv(parent *Env) *Env {
	return &Env{
		parent: parent,
		values: make(map[string]Value),
	}
}

// Define binds name to val in the current environment frame.
func (e *Env) Define(name string, val Value) {
	e.values[name] = val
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

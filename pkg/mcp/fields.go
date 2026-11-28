package mcp

import (
	"fmt"
	"reflect"
	"sort"
	"strings"
)

// Projector selects named fields from values of type T.
// Build one per model type at init; it is read-only afterwards, so safe for concurrent use.
type Projector[T any] struct {
	index     map[string][]int
	deny      map[string]bool
	overrides map[string]func(*T) any
	defaults  []string
	idField   string
}

type Option[T any] func(*Projector[T])

func WithDeny[T any](names ...string) Option[T] {
	return func(p *Projector[T]) {
		for _, n := range names {
			p.deny[n] = true
		}
	}
}

func WithOverride[T any](name string, fn func(*T) any) Option[T] {
	return func(p *Projector[T]) { p.overrides[name] = fn }
}

func WithDefaults[T any](names ...string) Option[T] {
	return func(p *Projector[T]) { p.defaults = names }
}

// WithIDField sets the field always included in output (default "id").
func WithIDField[T any](name string) Option[T] {
	return func(p *Projector[T]) { p.idField = name }
}

func NewProjector[T any](opts ...Option[T]) *Projector[T] {
	p := &Projector[T]{
		deny:      map[string]bool{},
		overrides: map[string]func(*T) any{},
		idField:   "id",
	}
	for _, o := range opts {
		o(p)
	}
	t := reflect.TypeFor[T]()
	if t.Kind() != reflect.Struct {
		panic(fmt.Sprintf("mcp: Projector needs a struct type, got %s", t))
	}
	p.index = p.buildIndex(t)
	// overrides may add virtual fields that don't exist on the struct
	for name := range p.overrides {
		if _, ok := p.index[name]; !ok && !p.deny[name] {
			p.index[name] = nil
		}
	}
	if len(p.defaults) == 0 {
		p.defaults = []string{p.idField}
	}
	return p
}

func (p *Projector[T]) buildIndex(t reflect.Type) map[string][]int {
	type entry struct {
		path  []int
		depth int
	}
	found := map[string]entry{}

	var walk func(t reflect.Type, prefix []int, depth int)
	walk = func(t reflect.Type, prefix []int, depth int) {
		for i := 0; i < t.NumField(); i++ {
			f := t.Field(i)
			path := append(append([]int{}, prefix...), i)

			tag := f.Tag.Get("json")
			if tag == "-" {
				continue
			}
			name := strings.Split(tag, ",")[0]

			if f.Anonymous && name == "" {
				ft := f.Type
				if ft.Kind() == reflect.Pointer {
					ft = ft.Elem()
				}
				if ft.Kind() == reflect.Struct {
					walk(ft, path, depth+1) // flatten embedded structs, e.g. gorm.Model
					continue
				}
			}
			if !f.IsExported() {
				continue
			}
			if name == "" {
				name = f.Name
			}
			if p.deny[name] {
				continue
			}
			// shallower field wins, as with encoding/json
			if cur, ok := found[name]; !ok || depth < cur.depth {
				found[name] = entry{path, depth}
			}
		}
	}
	walk(t, nil, 0)

	idx := make(map[string][]int, len(found))
	for n, e := range found {
		idx[n] = e.path
	}
	return idx
}

// Names returns the sorted valid field names, for tool descriptions and errors.
func (p *Projector[T]) Names() []string {
	names := make([]string, 0, len(p.index))
	for n := range p.index {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

// Resolve validates requested names; empty means defaults. The ID field is always included.
func (p *Projector[T]) Resolve(requested []string) ([]string, error) {
	if len(requested) == 0 {
		return p.defaults, nil
	}
	out := []string{}
	seen := map[string]bool{}
	add := func(n string) {
		if !seen[n] {
			seen[n] = true
			out = append(out, n)
		}
	}
	if _, ok := p.index[p.idField]; ok {
		add(p.idField)
	}
	var unknown []string
	for _, f := range requested {
		f = strings.TrimSpace(f)
		if _, ok := p.index[f]; !ok {
			unknown = append(unknown, f)
			continue
		}
		add(f)
	}
	if len(unknown) > 0 {
		return nil, fmt.Errorf("unknown fields %v; valid fields: %s", unknown, strings.Join(p.Names(), ", "))
	}
	return out, nil
}

// Project extracts the given (already resolved) fields from v.
func (p *Projector[T]) Project(v *T, fields []string) map[string]any {
	rv := reflect.ValueOf(v).Elem()
	m := make(map[string]any, len(fields))
	for _, f := range fields {
		if fn, ok := p.overrides[f]; ok {
			m[f] = fn(v)
			continue
		}
		fv, err := rv.FieldByIndexErr(p.index[f]) // safe through nil embedded pointers
		if err != nil {
			continue
		}
		m[f] = fv.Interface()
	}
	return m
}

// ProjectAll is the usual call from a list handler.
func (p *Projector[T]) ProjectAll(items []T, fields []string) []map[string]any {
	out := make([]map[string]any, 0, len(items))
	for i := range items {
		out = append(out, p.Project(&items[i], fields))
	}
	return out
}

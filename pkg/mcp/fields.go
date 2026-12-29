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
	rels      map[string]relation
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
func (p *Projector[T]) SetDefaults(names []string) {
	p.defaults = names
}

// WithIDField sets the field always included in output (default "id").
func WithIDField[T any](name string) Option[T] {
	return func(p *Projector[T]) { p.idField = name }
}

func NewProjector[T any](opts ...Option[T]) *Projector[T] {
	p := &Projector[T]{
		deny:      map[string]bool{},
		overrides: map[string]func(*T) any{},
		rels:      map[string]relation{}, // <-- new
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
	for n := range p.rels {
		delete(p.index, n)
	}
	// overrides may add virtual fields that don't exist on the struct
	for name := range p.overrides {
		if _, ok := p.index[name]; !ok && !p.deny[name] {
			p.index[name] = nil
		}
	}
	for _, d := range p.defaults {
		if _, ok := p.index[d]; !ok {
			panic(fmt.Sprintf("mcp: default field %q is not a valid field of %s", d, t))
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
	for rel, r := range p.rels {
		for _, n := range r.names() {
			names = append(names, rel+"."+n)
		}
	}
	sort.Strings(names)
	return names
}

// Resolve validates requested names; empty means defaults. The ID field is always included.
func (p *Projector[T]) Resolve(requested []string) (Selection, error) {
	if len(requested) == 0 {
		return Selection{Top: p.defaults}, nil
	}
	sel := Selection{Rel: map[string][]string{}}
	seen := map[string]bool{}
	add := func(n string) {
		if !seen[n] {
			seen[n] = true
			sel.Top = append(sel.Top, n)
		}
	}
	if _, ok := p.index[p.idField]; ok {
		add(p.idField)
	}
	subs := map[string][]string{}
	var unknown []string
	for _, f := range requested {
		f = strings.TrimSpace(f)
		if rel, sub, ok := strings.Cut(f, "."); ok {
			if _, isRel := p.rels[rel]; isRel {
				subs[rel] = append(subs[rel], sub)
			} else {
				unknown = append(unknown, f)
			}
			continue
		}
		if _, isRel := p.rels[f]; isRel { // bare relation name => child defaults
			if _, ok := subs[f]; !ok {
				subs[f] = nil
			}
			continue
		}
		if _, ok := p.index[f]; !ok {
			unknown = append(unknown, f)
			continue
		}
		add(f)
	}
	if len(unknown) > 0 {
		return Selection{}, fmt.Errorf("unknown fields %v; valid fields: %s", unknown, strings.Join(p.Names(), ", "))
	}
	for rel, sub := range subs {
		fields, err := p.rels[rel].resolve(sub)
		if err != nil {
			return Selection{}, fmt.Errorf("%s: %w", rel, err)
		}
		sel.Rel[rel] = fields
	}
	return sel, nil
}

// Project extracts the given (already resolved) fields from v.
func (p *Projector[T]) Project(v *T, sel Selection) map[string]any {
	rv := reflect.ValueOf(v).Elem()
	m := make(map[string]any, len(sel.Top)+len(sel.Rel))
	for _, f := range sel.Top {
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
	for rel, fields := range sel.Rel {
		m[rel] = p.rels[rel].project(v, fields)
	}
	return m
}

func (p *Projector[T]) ProjectAll(items []T, sel Selection) []map[string]any {
	out := make([]map[string]any, 0, len(items))
	for i := range items {
		out = append(out, p.Project(&items[i], sel))
	}
	return out
}

type relation struct {
	names   func() []string
	resolve func([]string) ([]string, error)
	project func(parent any, fields []string) any
}

// add to Projector[T]:  rels map[string]relation   (init in NewProjector)

func WithRelation[T, E any](name string, child *Projector[E], get func(*T) []E) Option[T] {
	return func(p *Projector[T]) {
		p.rels[name] = relation{
			names: child.Names,
			resolve: func(s []string) ([]string, error) {
				sel, err := child.Resolve(s)
				return sel.Top, err // child relations ignored: depth 1 only
			},
			project: func(parent any, f []string) any {
				return child.ProjectAll(get(parent.(*T)), Selection{Top: f})
			},
		}
	}
}

// WithSingleRelation is WithRelation for a singular (non-slice) child, e.g.
// ExternalReferenceLink.ExternalReference.
func WithSingleRelation[T, E any](name string, child *Projector[E], get func(*T) E) Option[T] {
	return func(p *Projector[T]) {
		p.rels[name] = relation{
			names: child.Names,
			resolve: func(s []string) ([]string, error) {
				sel, err := child.Resolve(s)
				return sel.Top, err // child relations ignored: depth 1 only
			},
			project: func(parent any, f []string) any {
				v := get(parent.(*T))
				if reflect.ValueOf(v).IsZero() {
					return nil
				}
				return child.Project(&v, Selection{Top: f})
			},
		}
	}
}

type Selection struct {
	Top []string
	Rel map[string][]string // relation -> resolved child fields
}

func (s Selection) Needs(rel string) bool { _, ok := s.Rel[rel]; return ok }

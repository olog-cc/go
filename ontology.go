package olog

import (
	"sort"
	"strings"
)

// The ontology — a flat TSV of typed rules.
//
// The req / forbid / enum / rel / rfrom / rto vocabulary is inherited from
// x-cmd's ondb module; trans is the one thing olog adds, because it is the one
// thing that makes a log a state machine.

// TypeSpec is one concept.
type TypeSpec struct {
	Name    string
	States  []string
	Req     []string
	Forbid  []string
	Enums   map[string][]string
	Trans   [][2]string
	Initial []string
}

// HasStateMachine reports whether a type has transitions. A type has a state
// machine only if it has transitions.
func (t *TypeSpec) HasStateMachine() bool { return len(t.Trans) > 0 }

// RelSpec is one relation.
type RelSpec struct {
	Name string
	From []string
	To   []string
}

// Ontology is the whole thing.
type Ontology struct {
	Types map[string]*TypeSpec
	Rels  map[string]*RelSpec
}

// NewOntology returns an empty ontology.
func NewOntology() *Ontology {
	return &Ontology{
		Types: map[string]*TypeSpec{},
		Rels:  map[string]*RelSpec{},
	}
}

func (o *Ontology) typeSpec(name string) *TypeSpec {
	if t, ok := o.Types[name]; ok {
		return t
	}
	t := &TypeSpec{Name: name, Enums: map[string][]string{}}
	o.Types[name] = t
	return t
}

func (o *Ontology) relSpec(name string) *RelSpec {
	if r, ok := o.Rels[name]; ok {
		return r
	}
	r := &RelSpec{Name: name}
	o.Rels[name] = r
	return r
}

// DeriveInitial returns the states that appear as a "from" in some transition
// but never as a "to". Initial states are derived, not declared; "*" is not a
// state.
func DeriveInitial(t *TypeSpec) []string {
	tos := map[string]bool{}
	froms := []string{}
	seen := map[string]bool{}
	for _, tr := range t.Trans {
		tos[tr[1]] = true
		if tr[0] != "*" && !seen[tr[0]] {
			seen[tr[0]] = true
			froms = append(froms, tr[0])
		}
	}
	initial := []string{}
	for _, f := range froms {
		if !tos[f] {
			initial = append(initial, f)
		}
	}
	sort.Strings(initial)
	return initial
}

// ParseOntology parses an ontology. Directives may appear in any order; a type
// referenced before it is declared is created on the spot.
func ParseOntology(text string) *Ontology {
	o := NewOntology()

	for _, raw := range strings.Split(text, "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		f := strings.Fields(line)
		if len(f) == 0 {
			continue
		}

		switch f[0] {
		case "type":
			o.typeSpec(f[1])
		case "enum":
			t := o.typeSpec(f[1])
			prop := f[2]
			var values []string
			if len(f) > 3 {
				for _, v := range strings.Split(f[3], ",") {
					if v = strings.TrimSpace(v); v != "" {
						values = append(values, v)
					}
				}
			}
			if prop == "state" {
				t.States = values
			} else {
				t.Enums[prop] = values
			}
		case "trans":
			t := o.typeSpec(f[1])
			t.Trans = append(t.Trans, [2]string{f[2], f[3]})
		case "req":
			t := o.typeSpec(f[1])
			t.Req = append(t.Req, f[2])
		case "forbid":
			t := o.typeSpec(f[1])
			t.Forbid = append(t.Forbid, f[2])
		case "rel":
			o.relSpec(f[1])
		case "rfrom":
			r := o.relSpec(f[1])
			r.From = append(r.From, f[2])
		case "rto":
			r := o.relSpec(f[1])
			r.To = append(r.To, f[2])
		default:
			// unknown directives are ignored, not fatal
		}
	}

	for _, t := range o.Types {
		t.Initial = DeriveInitial(t)
	}
	return o
}

// ValidateOntology checks the ontology is coherent. It returns the problems
// found; empty means it is fine.
func ValidateOntology(o *Ontology) []string {
	problems := []string{}

	for _, t := range o.Types {
		if len(t.Trans) == 0 && len(t.States) > 0 {
			problems = append(problems, "type "+t.Name+" declares a state vocabulary but no transition — it has no state machine")
		}
		for _, tr := range t.Trans {
			if tr[0] != "*" && len(t.States) > 0 && !contains(t.States, tr[0]) {
				problems = append(problems, "type "+t.Name+" has a transition from \""+tr[0]+"\", which is not in its state vocabulary")
			}
			if len(t.States) > 0 && !contains(t.States, tr[1]) {
				problems = append(problems, "type "+t.Name+" has a transition to \""+tr[1]+"\", which is not in its state vocabulary")
			}
		}
		if len(t.States) != len(unique(t.States)) {
			problems = append(problems, "type "+t.Name+" has duplicate states in its vocabulary")
		}
		if len(t.Trans) > 0 && len(t.Initial) == 0 {
			problems = append(problems, "type "+t.Name+" has transitions but no initial state — every entity would be an unknown_entity")
		}
	}

	for _, r := range o.Rels {
		for _, t := range r.From {
			if _, ok := o.Types[t]; !ok {
				problems = append(problems, "relation "+r.Name+" allows subject type "+t+", which is not declared")
			}
		}
		for _, t := range r.To {
			if _, ok := o.Types[t]; !ok {
				problems = append(problems, "relation "+r.Name+" allows target type "+t+", which is not declared")
			}
		}
	}

	return problems
}

func contains(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

func unique(list []string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, x := range list {
		if !seen[x] {
			seen[x] = true
			out = append(out, x)
		}
	}
	return out
}

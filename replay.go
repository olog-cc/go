package olog

import (
	"fmt"
	"sort"
)

// Replay folds the log into a state machine.
//
// The fold never skips: every event is applied, and anomalies are reported
// alongside. A log that breaks the contract is still a log worth folding.

type replayCtx struct {
	states   map[string]map[string]*EntityState
	idIndex  map[string]int
	lastSeq  map[string]int64
	anomalies []Anomaly
}

func entityKey(entityType, id string) string { return entityType + "\x00" + id }

func newCtx() *replayCtx {
	return &replayCtx{
		states:   map[string]map[string]*EntityState{},
		idIndex:  map[string]int{},
		lastSeq:  map[string]int64{},
		anomalies: []Anomaly{},
	}
}

func (c *replayCtx) apply(e Event) {
	bucket, ok := c.states[e.Type]
	if !ok {
		bucket = map[string]*EntityState{}
		c.states[e.Type] = bucket
	}
	st, ok := bucket[e.ID]
	if !ok {
		st = &EntityState{Props: map[string]any{}}
		bucket[e.ID] = st
		c.idIndex[e.ID]++
	}
	st.State = e.Op
	for k, v := range e.Props {
		st.Props[k] = v
	}
	c.lastSeq[entityKey(e.Type, e.ID)] = e.Seq
}

// resolves reports whether the link target is an entity that exists already.
func (c *replayCtx) resolves(relTo []string, target string) bool {
	if len(relTo) == 1 {
		bucket, ok := c.states[relTo[0]]
		if !ok {
			return false
		}
		_, ok = bucket[target]
		return ok
	}
	return c.idIndex[target] > 0
}

func (c *replayCtx) checkState(e Event, t *TypeSpec) {
	if !t.HasStateMachine() {
		return // no state machine — op is free-form
	}

	if len(t.States) > 0 && !contains(t.States, e.Op) {
		c.anomalies = append(c.anomalies, Anomaly{
			Seq:    e.Seq,
			Kind:   KindInvalidProp,
			Type:   e.Type,
			ID:     e.ID,
			Op:     e.Op,
			Detail: fmt.Sprintf("%s %s: op %q is not in the state vocabulary (%s)", e.Type, e.ID, e.Op, join(t.States, ", ")),
		})
		return // do not also report a transition problem for the same event
	}

	current := ""
	known := false
	if bucket, ok := c.states[e.Type]; ok {
		if st, ok := bucket[e.ID]; ok {
			current = st.State
			known = true
		}
	}

	if !known {
		if !contains(t.Initial, e.Op) {
			c.anomalies = append(c.anomalies, Anomaly{
				Seq:    e.Seq,
				Kind:   KindUnknownEntity,
				Type:   e.Type,
				ID:     e.ID,
				Op:     e.Op,
				Detail: fmt.Sprintf("%s %s appeared with op %q; %q is not an initial state (%s)", e.Type, e.ID, e.Op, e.Op, join(t.Initial, ", ")),
			})
		}
		return
	}

	// A self-transition is always legal: it records facts or links without
	// moving the entity. That is how Link records a relationship.
	legal := e.Op == current
	if !legal {
		for _, tr := range t.Trans {
			if tr[1] == e.Op && (tr[0] == current || tr[0] == "*") {
				legal = true
				break
			}
		}
	}
	if !legal {
		c.anomalies = append(c.anomalies, Anomaly{
			Seq:    e.Seq,
			Kind:   KindIllegalTransition,
			Type:   e.Type,
			ID:     e.ID,
			Op:     e.Op,
			Detail: fmt.Sprintf("%s %s cannot go from %q to %q", e.Type, e.ID, current, e.Op),
		})
	}
}

func (c *replayCtx) checkLinks(e Event, o *Ontology) {
	// The relation names are sorted: Go's map iteration order is random, and
	// the anomalies must come out the same every time.
	for _, rel := range sortedMapKeys(e.Links) {
		targets := e.Links[rel]
		spec, ok := o.Rels[rel]
		if !ok {
			c.anomalies = append(c.anomalies, Anomaly{
				Seq:    e.Seq,
				Kind:   KindBadRelation,
				Type:   e.Type,
				ID:     e.ID,
				Op:     e.Op,
				Rel:    rel,
				Detail: fmt.Sprintf("relation %q is not declared in the ontology", rel),
			})
			continue
		}
		if len(spec.From) > 0 && !contains(spec.From, e.Type) {
			c.anomalies = append(c.anomalies, Anomaly{
				Seq:    e.Seq,
				Kind:   KindBadRelation,
				Type:   e.Type,
				ID:     e.ID,
				Op:     e.Op,
				Rel:    rel,
				Detail: fmt.Sprintf("%s may not be the subject of %s", e.Type, rel),
			})
			continue
		}
		for _, target := range targets {
			if !c.resolves(spec.To, target) {
				c.anomalies = append(c.anomalies, Anomaly{
					Seq:    e.Seq,
					Kind:   KindDanglingLink,
					Type:   e.Type,
					ID:     e.ID,
					Op:     e.Op,
					Rel:    rel,
					Target: target,
					Detail: fmt.Sprintf("%s %s -> %s -> %s does not exist", e.Type, e.ID, rel, target),
				})
			}
		}
	}
}

// Replay folds the events into a state machine.
func Replay(events []Event, o *Ontology) ReplayResult {
	c := newCtx()

	ordered := make([]Event, len(events))
	copy(ordered, events)
	sort.SliceStable(ordered, func(i, j int) bool { return ordered[i].Seq < ordered[j].Seq })

	// An ontology that declares no types at all is no contract — the log is then
	// folded in "casual" mode: states are still computed, but nothing is checked.
	// The moment you declare a type, the checks light up.
	strict := len(o.Types) > 0

	for _, e := range ordered {
		t, ok := o.Types[e.Type]
		if !ok {
			if strict {
				c.anomalies = append(c.anomalies, Anomaly{
					Seq:    e.Seq,
					Kind:   KindInvalidProp,
					Type:   e.Type,
					ID:     e.ID,
					Op:     e.Op,
					Detail: fmt.Sprintf("type %q is not declared in the ontology", e.Type),
				})
			}
			c.apply(e)
			continue
		}

		for _, prop := range t.Forbid {
			if _, ok := e.Props[prop]; ok {
				c.anomalies = append(c.anomalies, Anomaly{
					Seq:    e.Seq,
					Kind:   KindInvalidProp,
					Type:   e.Type,
					ID:     e.ID,
					Op:     e.Op,
					Detail: fmt.Sprintf("%s %s must not have property %q", e.Type, e.ID, prop),
				})
			}
		}
		for _, prop := range sortedKeys(t.Enums) {
			values := t.Enums[prop]
			if value, ok := e.Props[prop]; ok {
				text := fmt.Sprintf("%v", value)
				if !contains(values, text) {
					c.anomalies = append(c.anomalies, Anomaly{
						Seq:    e.Seq,
						Kind:   KindInvalidProp,
						Type:   e.Type,
						ID:     e.ID,
						Op:     e.Op,
						Detail: fmt.Sprintf("%s %s has property %q with disallowed value %q", e.Type, e.ID, prop, text),
					})
				}
			}
		}

		c.checkState(e, t)
		c.apply(e)
		c.checkLinks(e, o)
	}

	// Required properties are checked on the merged props, after the fold.
	for _, typeName := range sortedMapKeys(c.states) {
		bucket := c.states[typeName]
		t, ok := o.Types[typeName]
		if !ok {
			continue
		}
		for _, id := range sortedMapKeys(bucket) {
			st := bucket[id]
			for _, prop := range t.Req {
				if _, ok := st.Props[prop]; !ok {
					seq := c.lastSeq[entityKey(typeName, id)]
					c.anomalies = append(c.anomalies, Anomaly{
						Seq:    seq,
						Kind:   KindInvalidProp,
						Type:   typeName,
						ID:     id,
						Op:     st.State,
						Detail: fmt.Sprintf("%s %s is missing required property %q", typeName, id, prop),
					})
				}
			}
		}
	}

	// Stable sort by seq: fold-time anomalies keep their order within a seq.
	sort.SliceStable(c.anomalies, func(i, j int) bool { return c.anomalies[i].Seq < c.anomalies[j].Seq })

	states := map[string]map[string]EntityState{}
	for typeName, bucket := range c.states {
		out := map[string]EntityState{}
		for id, st := range bucket {
			out[id] = *st
		}
		states[typeName] = out
	}

	return ReplayResult{
		States:    states,
		Anomalies: c.anomalies,
		Timeline:  ordered,
	}
}

func join(list []string, sep string) string {
	out := ""
	for i, x := range list {
		if i > 0 {
			out += sep
		}
		out += x
	}
	return out
}

func sortedKeys(m map[string][]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func sortedMapKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

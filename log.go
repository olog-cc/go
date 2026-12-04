package olog

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// Olog is a log directory:
//
//	<dir>/ontology.tsv        the ontology
//	<dir>/olog.log.jsonl      the events, one per line, append-only
type Olog struct {
	Dir          string
	OntologyPath string
	LogPath      string
	// Run is the replay unit.
	Run      string
	Ontology *Ontology

	events  []Event
	nextSeq int64
}

// Open opens a log directory. The ontology may be empty — Validate will say so.
func Open(dir string) (*Olog, error) {
	o := &Olog{
		Dir:          dir,
		OntologyPath: filepath.Join(dir, "ontology.tsv"),
		LogPath:      filepath.Join(dir, "olog.log.jsonl"),
		Run:          "run",
	}
	if err := o.Reload(); err != nil {
		return nil, err
	}
	return o, nil
}

// Reload reads the ontology and the events from disk.
func (o *Olog) Reload() error {
	text := ""
	if data, err := os.ReadFile(o.OntologyPath); err == nil {
		text = string(data)
	} else if !os.IsNotExist(err) {
		return err
	}
	o.Ontology = ParseOntology(text)

	o.events = nil
	o.nextSeq = 0

	file, err := os.Open(o.LogPath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	defer file.Close()

	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 1024*1024), 1024*1024)
	for scanner.Scan() {
		line := scanner.Bytes()
		if len(line) == 0 {
			continue
		}
		var e Event
		if err := json.Unmarshal(line, &e); err != nil {
			return err
		}
		if e.Seq >= o.nextSeq {
			o.nextSeq = e.Seq + 1
		}
		o.events = append(o.events, e)
	}
	return scanner.Err()
}

// Events returns the events, in file order.
func (o *Olog) Events() []Event { return o.events }

// Emit appends one event.
//
// Props are the facts; links are the relationships to other entities. There is
// no level, no message, no context — the event names a state.
func (o *Olog) Emit(entityType, id, op string, props map[string]any) error {
	return o.EmitWith(entityType, id, op, props, nil)
}

// EmitWith appends one event with facts and relationships.
func (o *Olog) EmitWith(entityType, id, op string, props map[string]any, links map[string][]string) error {
	e := Event{
		Seq:   o.nextSeq,
		TS:    time.Now().UnixMilli(),
		Run:   o.Run,
		Type:  entityType,
		ID:    id,
		Op:    op,
		Props: props,
		Links: links,
	}
	o.nextSeq++
	return o.append(e)
}

// Link records a relationship between two entities.
//
// The subject's state does not change: the event's op is the state it is
// already in, which is always a legal self-transition.
func (o *Olog) Link(from, rel, to string) error {
	entityType, id, state, ok := o.Find(from)
	if !ok {
		return fmt.Errorf("link: no entity with id %q", from)
	}
	links := map[string][]string{rel: {to}}
	return o.EmitWith(entityType, id, state, nil, links)
}

// Replay folds the log into a state machine.
func (o *Olog) Replay() ReplayResult { return Replay(o.events, o.Ontology) }

// Validate returns the problems in the ontology itself. Empty means it is
// coherent.
func (o *Olog) Validate() []string { return ValidateOntology(o.Ontology) }

// Find returns the entity with this id, in any type — its current state.
func (o *Olog) Find(id string) (entityType string, entityID string, state string, ok bool) {
	for _, e := range o.events {
		if e.ID == id {
			entityType, entityID, state, ok = e.Type, e.ID, e.Op, true
		}
	}
	return
}

func (o *Olog) append(e Event) error {
	if dir := filepath.Dir(o.LogPath); dir != "" {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	data, err := json.Marshal(e)
	if err != nil {
		return err
	}
	file, err := os.OpenFile(o.LogPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer file.Close()
	if _, err := file.Write(append(data, '\n')); err != nil {
		return err
	}
	o.events = append(o.events, e)
	return nil
}

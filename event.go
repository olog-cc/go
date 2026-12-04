package olog

// The event — one line of JSONL.
//
// There is no level, no logger name, no MDC, no message. An event names an
// entity, the transition it made, the facts about it, and the entities it is
// related to.

// Event is one record in the log. Seq is the replay order.
type Event struct {
	Seq   int64              `json:"seq"`
	TS    int64              `json:"ts"`
	Run   string             `json:"run"`
	Type  string             `json:"type"`
	ID    string             `json:"id"`
	Op    string             `json:"op"`
	Props map[string]any     `json:"props,omitempty"`
	Links map[string][]string `json:"links,omitempty"`
}

// Anomaly is a contract violation found while folding.
//
// Detail is human-readable and is NOT normative; the fields around it are.
type Anomaly struct {
	Seq    int64  `json:"seq"`
	Kind   string `json:"kind"`
	Type   string `json:"type"`
	ID     string `json:"id"`
	Op     string `json:"op"`
	Rel    string `json:"rel"`
	Target string `json:"target"`
	Detail string `json:"detail,omitempty"`
}

// EntityState is the last Op seen for an entity, and its merged properties.
type EntityState struct {
	State string         `json:"state"`
	Props map[string]any `json:"props"`
}

// ReplayResult is the state machine, the anomalies, and the order it all
// happened in.
type ReplayResult struct {
	States    map[string]map[string]EntityState `json:"states"`
	Anomalies []Anomaly                          `json:"anomalies"`
	Timeline  []Event                            `json:"timeline"`
}

// The anomaly kinds.
const (
	KindIllegalTransition = "illegal_transition"
	KindUnknownEntity     = "unknown_entity"
	KindDanglingLink      = "dangling_link"
	KindInvalidProp       = "invalid_prop"
	KindBadRelation       = "bad_relation"
)

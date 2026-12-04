# olog (Go)

> **The log is the state machine.**

olog organizes logs with an **ontology**: every log line is one *typed state
transition* of one entity, and the ontology declares which transitions are legal.
Replay the log and you get a state machine — plus a list of the places where the
code broke its own contract.

- **Spec & downloads:** https://olog.cc
- **The skill:** https://olog.cc/SKILL.md
- **Other implementations:** `olog-cc/{ts,python,rust,java}`

## Install

```sh
go get github.com/olog-cc/go
```

## Use

```go
import "github.com/olog-cc/go"

log, err := olog.Open("./olog")
if err != nil {
    return err
}

log.Emit("Request", "req-7", "queued", map[string]any{"method": "GET", "path": "/api/x"})
log.Emit("Request", "req-7", "running", nil)
log.Emit("Request", "req-7", "completed", map[string]any{"code": 200})

result := log.Replay()
// result.States["Request"]["req-7"].State == "completed"
// len(result.Anomalies) == 0
```

Five actions: `Emit`, `Link`, `Replay`, `Validate`, `Open`. No logger object, no
level, no formatter, no global state.

## The directory

```
./olog/
├── ontology.tsv        the ontology
└── olog.log.jsonl      the events — JSONL, one per line, append-only
```

## The ontology

```
type	Request
enum	Request	state	queued,running,completed,failed
trans	Request	queued	running
trans	Request	running	completed
trans	Request	running	failed
```

`trans` is the one directive olog adds to x-cmd's `ondb` vocabulary: it is what
makes a log a state machine.

## Replay

Folding the events in `seq` order gives the states back, and reports what broke:

| Anomaly | What it means |
| --- | --- |
| `illegal_transition` | The code moved an entity somewhere the ontology forbids. |
| `unknown_entity` | An entity appeared without ever being created. |
| `dangling_link` | Something referenced an entity that does not exist yet. |
| `invalid_prop` | The event does not match the ontology's shape. |
| `bad_relation` | The link does not fit the ontology. |

**The fold never skips** — an anomaly is a report, not a rejection. The rest of
the log stays analyzable.

## Test

```sh
go test ./...
```

The suite runs the shared **consistency vector** — the same ontology, the same
log and the same expected result as every other olog implementation. If the
results differ, one of the implementations has drifted.

## License

Apache-2.0

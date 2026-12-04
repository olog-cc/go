package olog

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

const simpleOntology = "type\tRequest\n" +
	"enum\tRequest\tstate\tqueued,running,completed\n" +
	"trans\tRequest\tqueued\trunning\n" +
	"trans\tRequest\trunning\tcompleted\n"

func readVector(t *testing.T) (*Ontology, []Event, map[string]any) {
	t.Helper()
	onto := ParseOntology(readFile(t, "testdata/ontology.tsv"))

	data, err := os.ReadFile("testdata/log.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	events := []Event{}
	for _, line := range splitLines(string(data)) {
		var e Event
		if err := json.Unmarshal([]byte(line), &e); err != nil {
			t.Fatal(err)
		}
		events = append(events, e)
	}

	var expected map[string]any
	if err := json.Unmarshal([]byte(readFile(t, "testdata/expected.json")), &expected); err != nil {
		t.Fatal(err)
	}
	return onto, events, expected
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func splitLines(text string) []string {
	out := []string{}
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line != "" {
			out = append(out, line)
		}
	}
	return out
}

func tempDir(t *testing.T, name string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	return dir
}

func writeOntology(t *testing.T, dir, text string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, "ontology.tsv"), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestTheConsistencyVector(t *testing.T) {
	onto, events, expected := readVector(t)
	result := Replay(events, onto)

	// Compare parsed values, not raw JSON: the key order is not meaningful.
	got, err := json.Marshal(result.States)
	if err != nil {
		t.Fatal(err)
	}
	var gotAny, wantAny any
	if err := json.Unmarshal(got, &gotAny); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(mustMarshal(t, expected["states"]), &wantAny); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(gotAny, wantAny) {
		t.Fatalf("states mismatch:\n got %s\nwant %s", got, mustMarshal(t, expected["states"]))
	}

	// The anomaly fields that are normative — detail is prose and is not.
	wantAnomalies, _ := expected["anomalies"].([]any)
	if len(result.Anomalies) != len(wantAnomalies) {
		t.Fatalf("expected %d anomalies, got %d (%v)", len(wantAnomalies), len(result.Anomalies), result.Anomalies)
	}
	for i, a := range result.Anomalies {
		w, _ := wantAnomalies[i].(map[string]any)
		if w == nil {
			t.Fatalf("anomaly %d is malformed", i)
		}
		if a.Seq != int64(w["seq"].(float64)) {
			t.Fatalf("anomaly %d: seq %d != %v", i, a.Seq, w["seq"])
		}
		if a.Kind != w["kind"].(string) {
			t.Fatalf("anomaly %d: kind %q != %v", i, a.Kind, w["kind"])
		}
		if a.Type != w["type"].(string) {
			t.Fatalf("anomaly %d: type %q != %v", i, a.Type, w["type"])
		}
		if a.ID != w["id"].(string) {
			t.Fatalf("anomaly %d: id %q != %v", i, a.ID, w["id"])
		}
		if a.Op != w["op"].(string) {
			t.Fatalf("anomaly %d: op %q != %v", i, a.Op, w["op"])
		}
		if a.Rel != w["rel"].(string) {
			t.Fatalf("anomaly %d: rel %q != %v", i, a.Rel, w["rel"])
		}
		if a.Target != w["target"].(string) {
			t.Fatalf("anomaly %d: target %q != %v", i, a.Target, w["target"])
		}
	}
}

func TestTheOntologyValidates(t *testing.T) {
	dir := tempDir(t, "validate")
	writeOntology(t, dir, readFile(t, "testdata/ontology.tsv"))
	log, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if problems := log.Validate(); len(problems) != 0 {
		t.Fatalf("expected a clean ontology, got %v", problems)
	}
}

func TestReplayIsDeterministic(t *testing.T) {
	onto, events, _ := readVector(t)
	a := Replay(events, onto)
	b := Replay(events, onto)
	if !reflect.DeepEqual(a.Anomalies, b.Anomalies) {
		t.Fatal("anomalies differ between runs")
	}
}

func TestEmitThenReplay(t *testing.T) {
	dir := tempDir(t, "emit")
	writeOntology(t, dir, simpleOntology)

	log, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := log.Emit("Request", "a", "queued", map[string]any{"path": "/"}); err != nil {
		t.Fatal(err)
	}
	if err := log.Emit("Request", "a", "running", nil); err != nil {
		t.Fatal(err)
	}
	if err := log.Emit("Request", "a", "completed", map[string]any{"code": 200}); err != nil {
		t.Fatal(err)
	}

	result := log.Replay()
	if len(result.Anomalies) != 0 {
		t.Fatalf("expected no anomalies, got %v", result.Anomalies)
	}
	st := result.States["Request"]["a"]
	if st.State != "completed" {
		t.Fatalf("expected completed, got %q", st.State)
	}
	// The value comes straight from memory here, so it is an int; a value
	// read back from disk would be a float64. Either way it is 200.
	switch code := st.Props["code"].(type) {
	case float64:
		if code != 200 {
			t.Fatalf("expected code 200, got %v", code)
		}
	case int:
		if code != 200 {
			t.Fatalf("expected code 200, got %v", code)
		}
	default:
		t.Fatalf("expected code 200, got %v", st.Props["code"])
	}
}

func mustMarshal(t *testing.T, v any) []byte {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestAnIllegalTransitionIsReportedAndTheFoldContinues(t *testing.T) {
	dir := tempDir(t, "illegal")
	writeOntology(t, dir, simpleOntology)

	log, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := log.Emit("Request", "a", "queued", nil); err != nil {
		t.Fatal(err)
	}
	if err := log.Emit("Request", "a", "completed", nil); err != nil {
		t.Fatal(err)
	}

	result := log.Replay()
	if len(result.Anomalies) != 1 {
		t.Fatalf("expected 1 anomaly, got %v", result.Anomalies)
	}
	if result.Anomalies[0].Kind != KindIllegalTransition {
		t.Fatalf("expected illegal_transition, got %q", result.Anomalies[0].Kind)
	}
	if result.Anomalies[0].Seq != 1 {
		t.Fatalf("expected seq 1, got %d", result.Anomalies[0].Seq)
	}
	// the fold does not skip — the state is still applied
	if result.States["Request"]["a"].State != "completed" {
		t.Fatalf("expected completed, got %q", result.States["Request"]["a"].State)
	}
}

func TestASelfTransitionIsLegal(t *testing.T) {
	dir := tempDir(t, "self")
	writeOntology(t, dir, simpleOntology+
		"rel\tcaused_by\nrfrom\tcaused_by\tRequest\nrto\tcaused_by\tRequest\n")

	log, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := log.Emit("Request", "a", "queued", nil); err != nil {
		t.Fatal(err)
	}
	if err := log.Emit("Request", "b", "queued", nil); err != nil {
		t.Fatal(err)
	}
	if err := log.Emit("Request", "a", "running", nil); err != nil {
		t.Fatal(err)
	}
	if err := log.Link("a", "caused_by", "b"); err != nil {
		t.Fatal(err)
	}

	result := log.Replay()
	if len(result.Anomalies) != 0 {
		t.Fatalf("expected no anomalies, got %v", result.Anomalies)
	}
}

func TestADanglingLinkIsReported(t *testing.T) {
	dir := tempDir(t, "dangling")
	writeOntology(t, dir, simpleOntology+
		"rel\tcaused_by\nrfrom\tcaused_by\tRequest\nrto\tcaused_by\tRequest\n")

	log, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := log.Emit("Request", "a", "queued", nil); err != nil {
		t.Fatal(err)
	}
	if err := log.Link("a", "caused_by", "ghost"); err != nil {
		t.Fatal(err)
	}

	result := log.Replay()
	if len(result.Anomalies) != 1 {
		t.Fatalf("expected 1 anomaly, got %v", result.Anomalies)
	}
	if result.Anomalies[0].Kind != KindDanglingLink {
		t.Fatalf("expected dangling_link, got %q", result.Anomalies[0].Kind)
	}
	if result.Anomalies[0].Target != "ghost" {
		t.Fatalf("expected target ghost, got %q", result.Anomalies[0].Target)
	}
}

func TestAnEmptyOntologyIsCasual(t *testing.T) {
	dir := tempDir(t, "casual")
	// no ontology.tsv at all — and the log file does not exist yet
	log, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := log.Emit("Request", "a", "queued", nil); err != nil {
		t.Fatal(err)
	}
	if err := log.Emit("Request", "a", "running", nil); err != nil {
		t.Fatal(err)
	}

	result := log.Replay()
	if len(result.Anomalies) != 0 {
		t.Fatalf("expected no anomalies, got %v", result.Anomalies)
	}
	if result.States["Request"]["a"].State != "running" {
		t.Fatalf("expected running, got %q", result.States["Request"]["a"].State)
	}
}

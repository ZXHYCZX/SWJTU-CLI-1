package course

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"
	"time"
)

func TestRestartStopsAndRequiresReview(t *testing.T) {
	file := filepath.Join(t.TempDir(), "task.json")
	e := Engine{file: file}
	e.gate.send = func(method, path string, v any) (reply, error) {
		if path == selectPath {
			restarted := Engine{file: file}
			if err := restarted.restore(); err != nil || restarted.state.Blocked != "A" {
				t.Fatal("missing pending checkpoint", err)
			}
			return reply{}, errors.New("timeout")
		}
		raw := map[string]string{
			configPath:                  `{"courseSelectionSysConfig":{"courseMode":"realtime","courseTermID":126}}`,
			base + "/info":              `{"studentId":"example"}`,
			base + "/check-choose-time": "true",
			myPath:                      "[]",
			base + "-list/course-capacity?teachIds=A": `[{"teachId":"A","capacity":2,"chosenNum":1}]`,
		}
		return reply{Status: 200, Body: json.RawMessage(raw[path])}, nil
	}
	p := Plan{At: time.Now().Add(time.Hour), Confirm: "A", Choices: []Course{{ID: "A"}}}
	if err := e.schedule(p); err != nil {
		t.Fatal(err)
	}
	e.timer.Stop()
	restored := Engine{file: file}
	if err := restored.restore(); err != nil || restored.timer != nil || restored.state.Phase != "已中断" {
		t.Fatal(restored.state, err)
	}
	e.state.At = time.Now()
	e.run(e.seq)
	if e.state.Blocked != "A" {
		t.Fatal(e.state)
	}
	locked := Engine{file: file}
	if err := locked.restore(); err != nil || locked.schedule(p) == nil {
		t.Fatal("replay not blocked")
	}
}
func TestInsufficientBudget(t *testing.T) {
	e := Engine{}
	for i := 0; i < 15; i++ {
		e.gate.recent = append(e.gate.recent, time.Now())
	}
	if e.schedule(Plan{Choices: []Course{{ID: "A"}}, Confirm: "A"}) == nil {
		t.Fatal("accepted without capacity to verify")
	}
	if e.gate.remaining(time.Now().Add(time.Minute)) != minuteLimit {
		t.Fatal("budget did not recover")
	}
}

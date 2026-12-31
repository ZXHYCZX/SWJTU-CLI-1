package course

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"
)

func TestPreselection(t *testing.T) {
	for _, tc := range []struct {
		name, config, phase string
		writes              int
	}{
		{"oversubscribed", `{"courseMode":2,"courseTermID":126}`, "已申请", 1},
		{"missing-proof", `{"courseMode":"application","courseTermID":"126"}`, "待核对", 1},
		{"conflict", `{"courseMode":"2","courseTermID":126}`, "待核对", 1},
		{"limited", `{"courseMode":"2","courseTermID":126}`, "待核对", 1},
		{"duplicate", `{"courseMode":"2","courseTermID":126}`, "未提交", 0},
		{"unknown", `{"courseMode":9,"courseTermID":126}`, "未提交", 0},
		{"no-term", `{"courseMode":1}`, "未提交", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := &Engine{}
			writes := 0
			e.gate.send = func(method, path string, p any) (reply, error) {
				var body string
				switch path {
				case base + "/check-choose-time":
					body = "true"
				case configPath:
					body = `{"data":{"courseSelectionSysConfig":` + tc.config + `}}`
				case base + "/info":
					body = `{"studentId":"s"}`
				case myPath:
					body = `[{"teachId":"B"}]`
				case base + "-list/course-capacity?teachIds=A":
					body = fmt.Sprintf(`[{"teachId":"A","studentNumber":12,"fullNumber":10,"hasApplied":%t}]`, tc.name == "duplicate" || writes == 1 && tc.name != "missing-proof")
				case applyPath:
					writes++
					fields := p.(map[string]any)
					if fields["teachId"] != "A" || fields["applyAction"] != "add" || fields["chooseScore"] != 0 || fields["ignoreTimeConflict"] != false || fields["termId"] != nil {
						t.Fatal(fields)
					}
					body = `{"status":true}`
					if tc.name == "conflict" {
						body = `{"status":true,"data":{"data":{"needConfirm":true}}}`
					}
					if tc.name == "limited" {
						return reply{Status: 429}, nil
					}
				default:
					t.Fatal(path)
				}
				return reply{Status: 200, Body: json.RawMessage(body)}, nil
			}
			phase, msg, blocked := e.execute([]Course{{ID: "A"}, {ID: "B"}}, time.Now(), "s")
			if phase != tc.phase || writes != tc.writes || (phase == "待核对") != (blocked == "A") {
				t.Fatal(phase, msg, writes)
			}
		})
	}
}

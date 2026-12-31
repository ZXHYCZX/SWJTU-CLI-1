package course

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestNoRealtimeDirectPost(t *testing.T) {
	s := selectionStatus{Open: true, Term: "126", Mode: realtime}
	if _, _, err := s.submission("B"); err == nil {
		t.Fatal("constructed direct POST")
	}
	r, err := (&browserLink{}).send(selectPath, map[string]any{"teachId": "B"})
	if err != nil || r.Local == "" || r.Status != 0 {
		t.Fatal("direct browser request not blocked")
	}
}

func TestOneChoice(t *testing.T) {
	for _, tc := range []struct {
		name   string
		phase  string
		writes int
	}{
		{"full-first", "已核实", 1}, {"timeout", "待核对", 1}, {"lag", "待核对", 1}, {"conflict", "待核对", 1},
		{"timeout-enrolled", "已核实", 1},
		{"page-limited", "待核对", 1}, {"missing-row", "未提交", 0},
		{"unknown", "未提交", 0}, {"closed", "未提交", 0}, {"duplicate", "未提交", 0}, {"changed", "未提交", 0}, {"limit", "未提交", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			writes := 0
			e := &Engine{selectOnPage: func(c Course) error {
				if c.ID != "B" {
					t.Fatal("wrong course")
				}
				if tc.name == "missing-row" {
					return errNotSent
				}
				writes++
				switch tc.name {
				case "page-limited":
					return errPageLimited
				case "timeout", "conflict", "timeout-enrolled":
					return fmt.Errorf("unknown outcome")
				}
				return nil
			}}
			e.gate.send = func(path string, p any) (reply, error) {
				var value string
				switch path {
				case configPath:
					value = `{"courseSelectionSysConfig":{"courseMode":"1","courseTermID":"126"}}`
				case base + "/check-choose-time":
					value = fmt.Sprintf("{\"data\":%t}", tc.name != "closed")
				case base + "/info":
					value = `{"data":{"studentId":"s"}}`
				case myPath:
					value = `{"data":[]}`
					if tc.name == "duplicate" || writes > 0 && tc.name != "lag" && tc.name != "conflict" && tc.name != "timeout" {
						value = `{"data":[{"teachId":"B"}]}`
					}
				case base + "-list/course-capacity?teachIds=A%2CB":
					if tc.name == "limit" {
						return reply{Status: 429, Retry: "420"}, nil
					}
					value = `[{"teachId":"B","capacity":3,"chosenNum":2},{"teachId":"A","capacity":2,"chosenNum":2}]`
					if tc.name == "unknown" {
						value = `[{"teachId":"B","capacity":3,"chosenNum":2}]`
					}
				default:
					t.Fatal(path)
				}
				return reply{Status: 200, Body: json.RawMessage(value)}, nil
			}
			owner := "s"
			if tc.name == "changed" {
				owner = "other"
			}
			phase, msg, block := e.execute([]Course{{ID: "A"}, {ID: "B"}}, time.Now(), owner)
			if phase != tc.phase || writes != tc.writes || (block != "") != (phase == "待核对") {
				t.Fatal(phase, msg, writes, block)
			}
			if tc.name == "limit" && time.Until(e.gate.pause) < 419*time.Second {
				t.Fatal("Retry-After ignored")
			}
			if tc.name == "page-limited" && time.Until(e.gate.pause) < 299*time.Second {
				t.Fatal("page limit ignored")
			}
		})
	}
}
func TestCancelAndDuplicate(t *testing.T) {
	calls := 0
	e := &Engine{gate: gateway{send: func(path string, p any) (reply, error) {
		calls++
		return reply{Status: 200, Body: json.RawMessage(`{"data":{"studentId":"s"}}`)}, nil
	}}}
	p := Plan{Choices: []Course{{ID: "B"}}, At: time.Now().Add(time.Hour), Confirm: "B"}
	if err := e.schedule(p); err != nil {
		t.Fatal(err)
	}
	if e.schedule(p) == nil {
		t.Fatal("duplicate accepted")
	}
	seq := e.seq
	if err := e.cancel(); err != nil {
		t.Fatal(err)
	}
	e.run(seq)
	if calls != 1 || e.snapshot().Phase != "已取消" {
		t.Fatal(e.snapshot())
	}
}
func TestAccessErrors(t *testing.T) {
	for _, tc := range []struct {
		r    reply
		want string
	}{
		{reply{Local: "wrong-page"}, "未发送请求"},
		{reply{Status: 403}, "拒绝访问"},
		{reply{Status: 401}, "身份验证"},
	} {
		g := gateway{send: func(string, any) (reply, error) { return tc.r, nil }}
		_, err := g.request(myPath, nil)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatal(tc.want, err)
		}
	}
}

func TestCapacityFields(t *testing.T) {
	g := gateway{send: func(string, any) (reply, error) {
		return reply{Status: 200, Body: json.RawMessage(`{"data":[{"teachId":"A","studentNumber":0,"applyNumber":7,"fullNumber":10,"hasApplied":true},{"teachId":"B","fullNumber":20,"applyNumber":1}]}`)}, nil
	}}
	rows, err := g.capacity([]string{"A", "B"})
	if err != nil || len(rows) != 2 || *rows[0].Capacity != 10 || *rows[0].Chosen != 0 || *rows[0].Applications != 7 || !rows[0].Applied || rows[1].Chosen != nil {
		t.Fatal(rows, err)
	}
}
func TestCrossOrigin(t *testing.T) {
	e := &Engine{}
	r := httptest.NewRequest("POST", "http://"+Address+"/cancel", strings.NewReader("{}"))
	r.Header.Set("Origin", "https://example.org")
	r.Header.Set("X-Course", "1")
	w := httptest.NewRecorder()
	e.ServeHTTP(w, r)
	if w.Code != 403 {
		t.Fatal(w.Code)
	}
}

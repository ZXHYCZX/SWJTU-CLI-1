package course

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestRealtimeSelectPayload(t *testing.T) {
	s := selectionStatus{Open: true, Term: "126", Mode: realtime}
	path, p, err := s.submission("B")
	if err != nil || path != selectPath || p["termId"] != "126" || p["teachId"] != "B" ||
		p["ignoreTimeConflict"] != false || p["courseSelectionClient"] != "web" {
		t.Fatal(path, p, err)
	}
	s.Mode = application
	path, p, err = s.submission("B")
	if err != nil || path != applyPath || p["applyAction"] != "add" || p["chooseScore"] != 0 {
		t.Fatal(path, p, err)
	}
}

func TestDropSubmission(t *testing.T) {
	s := selectionStatus{Open: true, Term: "126", Mode: realtime}
	method, path, p, err := s.dropSubmission("B")
	if err != nil || method != "POST" || path != dropPath || p["termId"] != "126" ||
		p["teachId"] != "B" || p["courseSelectionClient"] != "web" {
		t.Fatal(method, path, p, err)
	}
	s.Mode = application
	method, path, p, err = s.dropSubmission("B")
	if err != nil || method != "DELETE" || path != base+"-list/B" || p["courseSelectionClient"] != "web" {
		t.Fatal(method, path, p, err)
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
		{"limited", "待核对", 1}, {"not-sent", "未提交", 0},
		{"unknown", "未提交", 0}, {"closed", "未提交", 0}, {"duplicate", "未提交", 0}, {"changed", "未提交", 0}, {"limit", "未提交", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			writes := 0
			e := &Engine{}
			e.gate.send = func(method, path string, p any) (reply, error) {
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
					if tc.name == "duplicate" || (writes > 0 && tc.name != "lag" && tc.name != "conflict" && tc.name != "limited" && tc.name != "timeout" && tc.name != "not-sent") {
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
				case selectPath:
					if method != "POST" {
						t.Fatal("select method", method)
					}
					if p == nil {
						t.Fatal("select without payload")
					}
					if tc.name == "not-sent" {
						return reply{Local: "no-session"}, nil
					}
					writes++
					switch tc.name {
					case "timeout":
						return reply{Status: 500, Body: json.RawMessage(`{"error":"boom"}`)}, nil
					case "conflict":
						return reply{Status: 200, Body: json.RawMessage(`{"success":false,"errorCode":"TIME_CONFLICT_CONFIRM","msg":"时间冲突"}`)}, nil
					case "limited":
						return reply{Status: 429, Retry: "420"}, nil
					default:
						return reply{Status: 200, Body: json.RawMessage(`{"success":true,"msg":"选课成功"}`)}, nil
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
			if tc.name == "limited" && time.Until(e.gate.pause) < 419*time.Second {
				t.Fatal("Retry-After ignored on select")
			}
		})
	}
}
func TestCancelAndDuplicate(t *testing.T) {
	calls := 0
	e := &Engine{gate: gateway{send: func(method, path string, p any) (reply, error) {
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
		{reply{Status: 302}, "身份验证"},
	} {
		g := gateway{send: func(method, path string, p any) (reply, error) { return tc.r, nil }}
		_, err := g.request(myPath, nil)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatal(tc.want, err)
		}
	}
}

func TestCapacityFields(t *testing.T) {
	g := gateway{send: func(method, path string, p any) (reply, error) {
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

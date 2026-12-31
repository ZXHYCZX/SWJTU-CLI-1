package course

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type dropHarness struct {
	engine  *Engine
	writes  int
	calls   []string
	file    string
	mode    string
	present bool
}

func newDropHarness(t *testing.T, mode string, presentAfter bool, result dropResult) *dropHarness {
	t.Helper()
	h := &dropHarness{file: filepath.Join(t.TempDir(), "course-task.json"), mode: mode}
	myCalls := 0
	h.engine = &Engine{file: h.file}
	h.engine.dropOnPage = func(c Course) (dropResult, error) {
		if c.ID != "B" || c.Name != "测试课程" {
			t.Fatalf("unexpected drop target: %#v", c)
		}
		h.writes++
		h.calls = append(h.calls, "dropOnPage")
		if result.Outcome == "unknown" {
			return result, os.ErrDeadlineExceeded
		}
		if result.Outcome == "error" {
			return result, os.ErrInvalid
		}
		return result, nil
	}
	modeValue := "1"
	if mode == application {
		modeValue = "2"
	}
	h.engine.gate.send = func(path string, payload any) (reply, error) {
		h.calls = append(h.calls, path)
		if payload != nil {
			t.Fatalf("unexpected write through direct transport: %s", path)
		}
		var value string
		switch path {
		case base + "/info":
			value = `{"data":{"studentId":"s"}}`
		case base + "/check-choose-time":
			value = "true"
		case configPath:
			value = `{"courseSelectionSysConfig":{"courseMode":"` + modeValue + `","courseTermID":"126","courseTermName":"2026-2027第2学期"}}`
		case myPath:
			myCalls++
			listed := true
			if myCalls >= 2 {
				listed = presentAfter
			}
			if listed {
				value = `{"data":[{"teachId":"B","courseCode":"T1","courseName":"测试课程"}]}`
			} else {
				value = `{"data":[]}`
			}
		default:
			t.Fatalf("unexpected request: %s", path)
		}
		return reply{Status: 200, Body: json.RawMessage(value)}, nil
	}
	return h
}

func TestDropRealtimeVerified(t *testing.T) {
	h := newDropHarness(t, realtime, false, dropResult{Outcome: "ok", Message: "退课成功"})
	if err := h.engine.drop(Plan{Choices: []Course{{ID: "B"}}, Confirm: "B"}); err != nil {
		t.Fatal(err)
	}
	s := h.engine.snapshot()
	if s.Phase != "已退课" || s.Blocked != "" || h.writes != 1 {
		t.Fatal(s, h.writes)
	}
	if _, err := os.Stat(h.file); !os.IsNotExist(err) {
		t.Fatal("checkpoint not cleared", err)
	}
	if strings.Join(h.calls, ",") == "" || !strings.Contains(strings.Join(h.calls, ","), "dropOnPage") {
		t.Fatal(h.calls)
	}
	if h.engine.gate.nextWrite.Before(time.Now().Add(20 * time.Second)) {
		t.Fatal("write cooldown not set")
	}
}

func TestDropUnknownOutcomeBlocksUntilReviewed(t *testing.T) {
	h := newDropHarness(t, realtime, true, dropResult{Outcome: "unknown", Message: "官网页面中断，无法确定是否已退课"})
	err := h.engine.drop(Plan{Choices: []Course{{ID: "B"}}, Confirm: "B"})
	if err == nil || !strings.Contains(err.Error(), "勿重复提交") {
		t.Fatal(err)
	}
	s := h.engine.snapshot()
	if s.Phase != "待核对" || s.Blocked != "B" || h.writes != 1 {
		t.Fatal(s, h.writes)
	}
	restored := Engine{file: h.file}
	if err := restored.restore(); err != nil {
		t.Fatal(err)
	}
	if restored.state.Blocked != "B" || restored.state.Phase != "待核对" {
		t.Fatal(restored.state)
	}
	if restored.schedule(Plan{Choices: []Course{{ID: "A"}}, At: time.Now().Add(time.Hour), Confirm: "A"}) == nil {
		t.Fatal("pending drop did not block new tasks")
	}
	if restored.drop(Plan{Choices: []Course{{ID: "B"}}, Confirm: "B"}) == nil {
		t.Fatal("pending drop did not block another drop")
	}
}

func TestDropExplicitErrorDoesNotBlock(t *testing.T) {
	h := newDropHarness(t, realtime, true, dropResult{Outcome: "error", Message: "退课失败：已过退课时间"})
	err := h.engine.drop(Plan{Choices: []Course{{ID: "B"}}, Confirm: "B"})
	if err == nil || !strings.Contains(err.Error(), "已过退课时间") {
		t.Fatal(err)
	}
	s := h.engine.snapshot()
	if s.Phase != "未退课" || s.Blocked != "" || h.writes != 1 {
		t.Fatal(s, h.writes)
	}
	if _, err := os.Stat(h.file); !os.IsNotExist(err) {
		t.Fatal("checkpoint not cleared", err)
	}
}

func TestDropNotSentDoesNotBlockOrCooldown(t *testing.T) {
	h := newDropHarness(t, realtime, true, dropResult{Outcome: "notsent", Message: "请在独立窗口打开官网「选课结果查询」页面并确认目标课程在列表中"})
	err := h.engine.drop(Plan{Choices: []Course{{ID: "B"}}, Confirm: "B"})
	if err == nil || !strings.Contains(err.Error(), "选课结果查询") {
		t.Fatal(err)
	}
	s := h.engine.snapshot()
	if s.Phase != "未提交" || s.Blocked != "" || h.writes != 1 {
		t.Fatal(s, h.writes)
	}
	if !h.engine.gate.nextWrite.IsZero() {
		t.Fatal("notsent drop should not start write cooldown")
	}
	if len(h.engine.gate.recent) != 5 {
		t.Fatal("notsent drop should not consume a write slot", len(h.engine.gate.recent))
	}
	if _, err := os.Stat(h.file); !os.IsNotExist(err) {
		t.Fatal("checkpoint not cleared", err)
	}
}

func TestDropApplicationWaitsForReview(t *testing.T) {
	h := newDropHarness(t, application, true, dropResult{Outcome: "ok", Message: "退课申请已提交，请等待审核"})
	if err := h.engine.drop(Plan{Choices: []Course{{ID: "B"}}, Confirm: "B"}); err != nil {
		t.Fatal(err)
	}
	s := h.engine.snapshot()
	if s.Phase != "已申请" || s.Blocked != "" || !strings.Contains(s.Events[len(s.Events)-1].Message, "退课申请已提交") {
		t.Fatal(s)
	}
}

func TestDropValidationAndBusyState(t *testing.T) {
	e := &Engine{}
	for _, p := range []Plan{
		{Choices: []Course{{ID: "B"}}, Confirm: "C"},
		{Choices: []Course{{ID: "B"}, {ID: "C"}}, Confirm: "B,C"},
		{Choices: []Course{{ID: "bad id!"}}, Confirm: "bad id!"},
	} {
		if err := e.drop(p); err == nil {
			t.Fatal("invalid plan accepted", p)
		}
	}
	e.state.Blocked = "X"
	if err := e.drop(Plan{Choices: []Course{{ID: "B"}}, Confirm: "B"}); err == nil {
		t.Fatal("blocked engine accepted drop")
	}
}

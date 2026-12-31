package course

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"time"
)

type Plan struct {
	Choices []Course
	At      time.Time
	Confirm string
}
type Event struct {
	At      string
	Message string
}
type State struct {
	Mode    string
	Term    string
	Choices []Course
	At      time.Time
	Phase   string
	Events  []Event
	Blocked string
}
type Engine struct {
	selectOnPage func(Course) error
	dropOnPage   func(Course) (dropResult, error)
	link         *browserLink
	file         string
	mu           sync.Mutex
	busy         sync.Mutex
	gate         gateway
	state        State
	timer        *time.Timer
	seq          int
	owner        string
}

func (e *Engine) log(msg string) {
	e.state.Events = append(e.state.Events, Event{time.Now().Format("15:04:05"), msg})
	if len(e.state.Events) > 60 {
		e.state.Events = e.state.Events[1:]
	}
}
func (e *Engine) snapshot() State {
	e.mu.Lock()
	defer e.mu.Unlock()
	s := e.state
	s.Events = append([]Event(nil), s.Events...)
	return s
}

var validID = regexp.MustCompile("^[A-Za-z0-9_-]{1,40}$")

func idsOf(cs []Course) []string {
	ids := []string{}
	for _, c := range cs {
		ids = append(ids, c.ID)
	}
	return ids
}
func find(cs []Course, id string) *Course {
	for i := range cs {
		if cs[i].ID == id {
			return &cs[i]
		}
	}
	return nil
}
func (g *gateway) identity() (string, error) {
	raw, err := g.request(base+"/info", nil)
	if err != nil {
		return "", err
	}
	var info struct{ StudentID any }
	if json.Unmarshal(raw, &info) != nil || info.StudentID == nil || fmt.Sprint(info.StudentID) == "" {
		return "", errors.New("无法确认当前登录账号")
	}
	return fmt.Sprint(info.StudentID), nil
}
func (e *Engine) schedule(p Plan) error {
	if len(p.Choices) < 1 || len(p.Choices) > 5 || p.Confirm != strings.Join(idsOf(p.Choices), ",") {
		return errors.New("请确认 1 至 5 个候选教学班及其顺序")
	}
	seen := map[string]bool{}
	for _, c := range p.Choices {
		if !validID.MatchString(c.ID) || seen[strings.ToUpper(c.ID)] || c.Class < 0 || len(c.Code) > 64 {
			return errors.New("教学班号重复或格式错误")
		}
		seen[strings.ToUpper(c.ID)] = true
	}
	if !p.At.IsZero() && (!p.At.After(time.Now()) || time.Until(p.At) > 24*time.Hour) {
		return errors.New("定时须在未来 24 小时内")
	}
	if !e.busy.TryLock() {
		return errors.New("正在查询或提交，请稍后再试")
	}
	defer e.busy.Unlock()
	e.mu.Lock()
	if e.state.Phase == "等待中" || e.state.Phase == "执行中" || e.state.Blocked != "" {
		e.mu.Unlock()
		return errors.New("已有任务，或上次结果尚未核对")
	}
	e.mu.Unlock()
	when := p.At
	if when.IsZero() {
		when = time.Now()
	}
	if when.Before(e.gate.nextWrite) {
		return errors.New("尚在提交冷却期，请稍后执行")
	}
	// Include the identity check made when scheduling.
	if e.gate.remaining(when) < executionBudget+1 {
		return errors.New("执行时请求额度不足，请稍后再安排")
	}
	owner, err := e.gate.identity()
	if err != nil {
		return err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if p.At.IsZero() {
		p.At = time.Now()
	} else if !p.At.After(time.Now()) {
		return errors.New("时间已过，未创建任务")
	}
	if err := e.save(checkpoint{IDs: idsOf(p.Choices), At: p.At}); err != nil {
		return errors.New("无法保存任务记录，未创建任务")
	}
	e.seq++
	seq := e.seq
	e.owner = owner
	e.state.At = p.At
	e.state.Choices = p.Choices
	e.state.Phase = "等待中"
	e.state.Mode, e.state.Term = "", ""
	e.log("已确认顺序 " + p.Confirm + "，最多选一门")
	e.timer = time.AfterFunc(time.Until(p.At), func() { e.run(seq) })
	return nil
}
func (e *Engine) drop(p Plan) error {
	if len(p.Choices) != 1 || p.Confirm != p.Choices[0].ID || !validID.MatchString(p.Choices[0].ID) {
		return errors.New("请确认要退的教学班号")
	}
	if !e.busy.TryLock() {
		return errors.New("正在查询或提交，请稍后再试")
	}
	defer e.busy.Unlock()
	e.mu.Lock()
	if e.state.Phase == "等待中" || e.state.Phase == "执行中" || e.state.Blocked != "" {
		e.mu.Unlock()
		return errors.New("已有任务，或上次结果尚未核对")
	}
	e.mu.Unlock()
	g := &e.gate
	now := time.Now()
	if now.Before(g.nextWrite) {
		return errors.New("尚在提交冷却期，请稍后执行")
	}
	if g.remaining(now) < executionBudget {
		return errors.New("本地请求额度不足，请稍后执行")
	}
	owner, err := g.identity()
	if err != nil {
		return err
	}
	e.mu.Lock()
	e.owner = owner
	e.state.Mode, e.state.Term = "", ""
	e.state.Choices = append([]Course(nil), p.Choices...)
	e.state.At = now
	e.state.Phase = "执行中"
	e.state.Blocked = ""
	e.log("提交退课 " + p.Choices[0].ID + "，不自动重试")
	e.mu.Unlock()
	phase, msg, blocked := e.executeDrop(p.Choices[0], owner)
	e.mu.Lock()
	e.state.Phase, e.state.Blocked = phase, blocked
	e.log(msg)
	if blocked == "" {
		if e.clear() != nil {
			e.log("本地记录清理失败，重启后请核对任务")
		}
	}
	e.mu.Unlock()
	if phase != "已退课" && phase != "已申请" {
		return errors.New(msg)
	}
	return nil
}

func (e *Engine) executeDrop(c Course, owner string) (string, string, string) {
	g := &e.gate
	stop := func(msg string) (string, string, string) { return "未提交", msg, "" }
	if e.link != nil {
		if err := e.link.connect(); err != nil {
			return stop(err.Error())
		}
		e.link.pinned = true
		defer func() { e.link.pinned = false }()
	}
	s, err := g.status()
	if err != nil {
		return stop(err.Error())
	}
	if !s.Open {
		return stop("选课未开放，已停止")
	}
	e.mu.Lock()
	e.state.Mode, e.state.Term = s.Mode, s.Term
	e.log(s.Name + " · " + s.Label)
	e.mu.Unlock()
	account, err := g.identity()
	if err != nil {
		return stop(err.Error())
	}
	if account != owner {
		return stop("登录账号变化，已停止")
	}
	my, err := g.list(myPath)
	if err != nil {
		return stop(err.Error())
	}
	current := find(my, c.ID)
	if current == nil {
		return stop(c.ID + " 不在已选课程中，未提交")
	}
	if c.Name != "" && current.Name != "" && c.Name != current.Name {
		return stop("课程名称不匹配，未提交")
	}
	name := current.Name
	if e.dropOnPage == nil {
		return stop("未连接官网选课结果页面")
	}
	if g.remaining(time.Now()) < 2 || time.Now().Before(g.nextWrite) {
		return stop("本地请求额度或提交间隔不足，未提交")
	}
	if err := e.save(checkpoint{IDs: []string{c.ID}, At: time.Now(), Pending: c.ID, Action: "drop"}); err != nil {
		return stop("无法保存待核对记录，未提交")
	}
	e.mu.Lock()
	e.log("退课 " + c.ID + " " + name + "，不自动重试")
	e.mu.Unlock()
	g.recent = append(g.recent, time.Now())
	res, _ := e.dropOnPage(Course{ID: c.ID, Name: name})
	if res.Outcome == "notsent" {
		if len(g.recent) > 0 {
			g.recent = g.recent[:len(g.recent)-1]
		}
		return stop(res.Message)
	}
	g.nextWrite = time.Now().Add(30 * time.Second)
	if res.Outcome == "limited" {
		g.pause = time.Now().Add(5 * time.Minute)
	}
	pending := func(reason string) (string, string, string) {
		if reason == "" {
			reason = "结果未确认"
		}
		return "待核对", c.ID + " · " + reason + "。请核对学校课表，勿重复提交", c.ID
	}
	after, err := g.list(myPath)
	if err != nil {
		return pending(err.Error())
	}
	if find(after, c.ID) == nil {
		return "已退课", c.ID + " 已从已选课程中移除", ""
	}
	if s.Mode == application {
		if res.Outcome == "ok" {
			msg := res.Message
			if msg == "" {
				msg = "退课申请已提交，请等待审核"
			}
			return "已申请", c.ID + " · " + msg, ""
		}
		if res.Outcome == "error" {
			msg := res.Message
			if msg == "" {
				msg = "退课申请失败"
			}
			return "未退课", msg, ""
		}
		return pending(res.Message)
	}
	if res.Outcome == "error" {
		msg := res.Message
		if msg == "" {
			msg = "平台未确认退课成功"
		}
		return "未退课", msg, ""
	}
	if res.Message != "" {
		return pending(res.Message)
	}
	return pending("已操作官网确认，已选列表尚未移除该课程，请检查官网提示")
}

func (e *Engine) cancel() error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.state.Phase != "等待中" {
		return errors.New("没有等待中的任务，已执行的提交不能撤回")
	}
	e.seq++
	e.timer.Stop()
	e.state.Phase = "已取消"
	e.log("用户取消任务")
	return e.clear()
}
func (e *Engine) run(seq int) {
	e.mu.Lock()
	if e.seq != seq || e.state.Phase != "等待中" {
		e.mu.Unlock()
		return
	}
	e.state.Phase = "执行中"
	e.log("检查开放状态、账号、已选课和名额")
	choices, at, owner := e.state.Choices, e.state.At, e.owner
	e.mu.Unlock()
	e.busy.Lock()
	defer e.busy.Unlock()
	phase, msg, blocked := e.execute(choices, at, owner)
	e.mu.Lock()
	defer e.mu.Unlock()
	e.state.Phase = phase
	e.state.Blocked = blocked
	e.log(msg)
	if blocked == "" && e.clear() != nil {
		e.log("本地记录清理失败，重启后请核对任务")
	}
}
func (e *Engine) execute(cs []Course, at time.Time, owner string) (string, string, string) {
	g := &e.gate
	stop := func(msg string) (string, string, string) { return "未提交", msg, "" }
	if time.Since(at) > 5*time.Second {
		return stop("错过执行时间，已取消")
	}
	if g.remaining(time.Now()) < executionBudget || time.Now().Before(g.nextWrite) {
		return stop("请求额度或提交间隔不足，已停止")
	}
	// Rebind between tasks only. Never change tabs between identity and submission.
	if e.link != nil {
		if err := e.link.connect(); err != nil {
			return stop(err.Error())
		}
		e.link.pinned = true
		defer func() { e.link.pinned = false }()
	}
	s, err := g.status()
	if err != nil {
		return stop(err.Error())
	}
	if !s.Open {
		return stop("选课未开放，已停止")
	}
	e.mu.Lock()
	e.state.Mode, e.state.Term = s.Mode, s.Term
	e.log(s.Name + " · " + s.Label)
	e.mu.Unlock()
	if s.Mode == application {
		cs = cs[:1]
	}
	account, err := g.identity()
	if err != nil {
		return stop(err.Error())
	}
	if account != owner {
		return stop("登录账号变化，已停止")
	}
	my, err := g.list(myPath)
	if err != nil {
		return stop(err.Error())
	}
	for _, c := range cs {
		if find(my, c.ID) != nil {
			return stop(c.ID + " 已在课表中")
		}
		for _, m := range my {
			if c.Code != "" && c.Code == m.Code {
				return stop("已选同课程的其他教学班，请先核对")
			}
		}
	}
	caps, err := g.capacity(idsOf(cs))
	if err != nil {
		return stop(err.Error())
	}
	for _, c := range caps {
		if c.Selected || c.Applied {
			return stop(c.ID + " 已选或已申请，请先核对结果")
		}
	}
	for _, c := range cs {
		row := find(caps, c.ID)
		if row == nil {
			return stop(c.ID + " 未返回教学班状态")
		}
		if s.Mode == realtime {
			if row.Capacity == nil || row.Chosen == nil || *row.Capacity <= 0 || *row.Chosen < 0 {
				return stop(c.ID + " 余量不明确")
			}
			if *row.Chosen >= *row.Capacity {
				continue
			}
		}
		if s.Mode == realtime && e.selectOnPage == nil {
			return stop("未连接官网选课页面")
		}
		if time.Since(at) > 45*time.Second {
			return stop("检查耗时过长，请重新确认")
		}
		if g.remaining(time.Now()) < 2 || time.Now().Before(g.nextWrite) {
			return stop("本地请求额度或提交间隔不足，未提交")
		}
		if err := e.save(checkpoint{IDs: idsOf(cs), At: at, Pending: c.ID}); err != nil {
			return stop("无法保存待核对记录，未提交")
		}
		e.mu.Lock()
		e.log("提交 " + c.ID + "，不自动重试")
		e.mu.Unlock()
		if s.Mode == realtime {
			g.recent = append(g.recent, time.Now())
			err = e.selectOnPage(c)
			if errors.Is(err, errPageLimited) {
				g.pause = time.Now().Add(5 * time.Minute)
			}
			if !errors.Is(err, errNotSent) {
				g.nextWrite = time.Now().Add(30 * time.Second)
			}
		} else {
			path, payload, buildErr := s.submission(c.ID)
			if buildErr != nil {
				return stop(buildErr.Error())
			}
			_, err = g.request(path, payload)
		}
		if errors.Is(err, errNotSent) {
			return stop(err.Error())
		}
		pending := func(reason string) (string, string, string) {
			return "待核对", c.ID + " · " + reason + "。请核对学校申请记录或课表，勿重复提交", c.ID
		}
		if err != nil && (s.Mode == application || errors.Is(err, errPageLimited)) {
			return pending(err.Error())
		}
		if s.Mode == application {
			updated, err := g.capacity([]string{c.ID})
			if err != nil {
				return pending(err.Error())
			}
			current := find(updated, c.ID)
			if current != nil && current.Applied {
				return "已申请", c.ID + " 申请已核实，等待学校公布结果", ""
			}
			return pending("尚未查到申请记录")
		}
		submitErr := err
		after, err := g.list(myPath)
		if err != nil {
			return pending(err.Error())
		}
		if find(after, c.ID) == nil {
			if submitErr != nil {
				return pending(submitErr.Error())
			}
			return pending("已操作官网确认，已选列表尚未显示，请检查官网提示")
		}
		return "已核实", c.ID + " 已出现在已选课程中", ""
	}
	return stop("候选班级均已满")
}

package course

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/chromedp/cdproto/runtime"
	"github.com/chromedp/cdproto/target"
	"github.com/chromedp/chromedp"
)

const origin = "https://yhxt.swjtu.edu.cn"
const loginHint = "请在 course login 窗口登录扬华学堂，并保持一个教学平台标签页打开"

var errNotSent = errors.New("本地检查未通过，未发送请求")

type reply struct {
	Local  string
	Status int
	Retry  string
	Body   json.RawMessage
}
type transport func(path string, body any) (reply, error)

// Hold the existing authorized tab for the lifetime of the local service.
// Closing the CLI must not close the user's login window.
type browserLink struct {
	pinned  bool
	id      string
	ctx     context.Context
	release context.CancelFunc
}

func (b *browserLink) connect() error {
	s, alive := inspect(b.id)
	if s.State != "connected" {
		return errors.New(s.Message)
	}
	id := s.id
	if b.id == id && b.ctx != nil && b.ctx.Err() == nil {
		return nil
	}
	if b.pinned {
		return errors.New("执行期间登录窗口发生变化，已停止。请核对后重新确认任务")
	}
	if alive && b.id != id && b.ctx != nil && b.ctx.Err() == nil {
		return errors.New("原窗口正在登录或已离开教学平台，请回到原窗口或关闭原标签页")
	}
	if b.release != nil {
		b.release()
	}
	alloc, free := chromedp.NewRemoteAllocator(context.Background(), debugURL)
	ctx, stop := chromedp.NewContext(alloc, chromedp.WithTargetID(target.ID(id)))
	b.id, b.ctx, b.release = id, ctx, func() { stop(); free() }
	timer := time.AfterFunc(12*time.Second, free)
	defer timer.Stop()
	if err := chromedp.Run(ctx); err != nil {
		b.id = ""
		return errors.New(loginHint)
	}
	return nil
}

// The session stays in the browser. No token or page HTML is returned to Go.
const invoke = `(async(args)=>{
 if(location.origin!=='https://yhxt.swjtu.edu.cn')return {local:'wrong-page'};
 const cookie=document.cookie.split(';').map(x=>x.trim()).find(x=>x.startsWith('ytoken='));
 if(!cookie || !cookie.slice(7))return {local:'no-session'};
 return new Promise(resolve=>{
   const xhr=new XMLHttpRequest();
   const query=args.body?'?'+new URLSearchParams(args.body).toString():'';
   xhr.open(args.body?'POST':'GET','/yethan'+args.path+query);
   xhr.timeout=12000;
   xhr.setRequestHeader('Content-Type','application/json');
   xhr.setRequestHeader('ytoken',cookie.slice(7));
   xhr.onload=()=>{
     let body=null;
     try{body=JSON.parse(xhr.responseText)}catch{}
     resolve({status:xhr.status,retry:xhr.getResponseHeader('Retry-After')||'',body});
   };
   xhr.onerror=xhr.onabort=xhr.ontimeout=()=>resolve({status:0});
   xhr.send(null);
 });
})`

//go:embed drop.js
var dropPage string

type dropResult struct {
	Outcome string `json:"outcome"`
	Message string `json:"message"`
}

func (b *browserLink) dropOnPage(c Course) (dropResult, error) {
	if err := b.connect(); err != nil {
		return dropResult{Outcome: "notsent", Message: err.Error()}, fmt.Errorf("%w：%v", errNotSent, err)
	}
	args, err := json.Marshal(Course{ID: c.ID, Name: c.Name})
	if err != nil {
		return dropResult{Outcome: "notsent", Message: "参数错误"}, errNotSent
	}
	ctx, cancel := context.WithTimeout(b.ctx, 95*time.Second)
	defer cancel()
	var r dropResult
	err = chromedp.Run(ctx, chromedp.Evaluate("("+dropPage+")("+string(args)+")", &r,
		func(p *runtime.EvaluateParams) *runtime.EvaluateParams { return p.WithAwaitPromise(true) }))
	if err != nil {
		return dropResult{Outcome: "unknown", Message: "官网页面中断，无法确定是否已退课"}, errors.New("官网页面中断，无法确定是否已退课")
	}
	switch r.Outcome {
	case "notsent":
		return r, fmt.Errorf("%w：%s", errNotSent, r.Message)
	case "limited":
		return r, errPageLimited
	case "error":
		if r.Message == "" {
			r.Message = "退课失败"
		}
		return r, errors.New(r.Message)
	case "ok":
		return r, nil
	case "unknown", "":
		if r.Message == "" {
			r.Message = "官网未返回明确结果"
		}
		r.Outcome = "unknown"
		return r, errors.New(r.Message)
	default:
		return dropResult{Outcome: "unknown", Message: "未知退课结果"}, errors.New("未知退课结果")
	}
}

//go:embed realtime.js
var realtimePage string

var errPageLimited = errors.New("官网提示限流，已暂停五分钟，请核对课表")

func (b *browserLink) selectOnPage(c Course) error {
	if err := b.connect(); err != nil {
		return fmt.Errorf("%w：%v", errNotSent, err)
	}
	args, err := json.Marshal(Course{ID: c.ID, Code: c.Code, Name: c.Name})
	if err != nil {
		return errNotSent
	}
	ctx, cancel := context.WithTimeout(b.ctx, 95*time.Second)
	defer cancel()
	var reason string
	err = chromedp.Run(ctx, chromedp.Evaluate("("+realtimePage+")("+string(args)+")", &reason,
		func(p *runtime.EvaluateParams) *runtime.EvaluateParams { return p.WithAwaitPromise(true) }))
	if err != nil {
		return errors.New("官网页面中断，无法确定是否已确认")
	}
	if reason == "limited" {
		return errPageLimited
	}
	if reason != "" {
		return fmt.Errorf("%w：%s", errNotSent, reason)
	}
	return nil
}

func (b *browserLink) send(path string, body any) (reply, error) {
	if path == selectPath {
		return reply{Local: "实时选课仅通过官网页面提交"}, nil
	}
	if err := b.connect(); err != nil {
		return reply{Local: err.Error()}, nil
	}
	args, _ := json.Marshal(map[string]any{"path": path, "body": body})
	ctx, cancel := context.WithTimeout(b.ctx, 16*time.Second)
	defer cancel()
	var r reply
	err := chromedp.Run(ctx, chromedp.Evaluate(invoke+"("+string(args)+")", &r, func(p *runtime.EvaluateParams) *runtime.EvaluateParams { return p.WithAwaitPromise(true) }))
	if err != nil {
		return reply{}, errors.New("浏览器请求中断")
	}
	return r, nil
}

type Course struct {
	ID           string `json:"teachId"`
	Code         string `json:"courseCode,omitempty"`
	Class        int    `json:"teachClassId,omitempty"`
	Name         string `json:"courseName,omitempty"`
	Teacher      string `json:"staffName,omitempty"`
	Time         string `json:"scheduleTime,omitempty"`
	Capacity     *int   `json:"capacity,omitempty"`
	Chosen       *int   `json:"chosenNum,omitempty"`
	Full         *int   `json:"fullNumber,omitempty"`
	Students     *int   `json:"studentNumber,omitempty"`
	Applications *int   `json:"applyNumber,omitempty"`
	Applied      bool   `json:"hasApplied,omitempty"`
	Selected     bool   `json:"hasSelected,omitempty"`
}

func rows(data json.RawMessage) ([]Course, error) {
	var list []Course
	if json.Unmarshal(data, &list) == nil && list != nil {
		return list, nil
	}
	var obj map[string]json.RawMessage
	if json.Unmarshal(data, &obj) == nil {
		for _, k := range []string{"records", "rows", "list"} {
			if json.Unmarshal(obj[k], &list) == nil && list != nil {
				return list, nil
			}
		}
	}
	return nil, errors.New("未能识别课程列表，已停止")
}

const base = "/register/student-course"
const myPath = base + "-list/my-courses"
const applyPath = base + "/apply"

type gateway struct {
	send             transport
	recent           []time.Time
	pause, nextWrite time.Time
}

const minuteLimit = 20

func (g *gateway) remaining(at time.Time) int {
	left := minuteLimit
	for _, t := range g.recent {
		if at.Sub(t) < time.Minute {
			left--
		}
	}
	return left
}

func (g *gateway) request(path string, payload any) (json.RawMessage, error) {
	now := time.Now()
	if now.Before(g.pause) {
		return nil, fmt.Errorf("平台请求已暂停至 %s", g.pause.Format("15:04:05"))
	}
	for len(g.recent) > 0 && now.Sub(g.recent[0]) >= time.Minute {
		g.recent = g.recent[1:]
	}
	if len(g.recent) >= minuteLimit {
		return nil, errors.New("已达到每分钟 20 次的本地上限")
	}
	if payload != nil && now.Before(g.nextWrite) {
		return nil, errors.New("提交间隔应至少为 30 秒")
	}
	g.recent = append(g.recent, now)
	r, err := g.send(path, payload)
	if r.Local != "" {
		g.recent = g.recent[:len(g.recent)-1]
		msg := r.Local
		if msg == "no-session" || msg == "wrong-page" {
			msg = loginHint
		}
		return nil, fmt.Errorf("%s（%w）", msg, errNotSent)
	}
	if payload != nil {
		g.nextWrite = time.Now().Add(30 * time.Second)
	}
	if err != nil {
		g.pause = time.Now().Add(time.Minute)
		return nil, err
	}
	var env struct {
		Code                any
		Message, Msg, Error string
		Data                json.RawMessage
		NeedConfirm         bool
		ErrorCode           string
		Success, Status     *bool
	}
	json.Unmarshal(r.Body, &env)
	code := fmt.Sprint(env.Code)
	msg := env.Message + env.Msg + env.Error
	if r.Status == 429 || code == "429" || strings.Contains(msg, "频繁") || strings.Contains(msg, "过快") || strings.Contains(msg, "限流") {
		g.pause = time.Now().Add(5 * time.Minute)
		if d, e := time.ParseDuration(r.Retry + "s"); e == nil && d > 5*time.Minute {
			g.pause = time.Now().Add(d)
		}
		if t, e := http.ParseTime(r.Retry); e == nil && t.After(g.pause) {
			g.pause = t
		}
		return nil, fmt.Errorf("平台限流，已暂停至 %s", g.pause.Local().Format("15:04:05"))
	}
	if r.Status == 403 || code == "403" {
		g.pause = time.Now().Add(time.Minute)
		return nil, errors.New("教学平台拒绝访问（403），请在官网核对选课权限与开放时间。已暂停 1 分钟，未自动重试")
	}
	if r.Status == 401 || code == "401" || strings.Contains(msg, "重新登录") || strings.Contains(msg, "未登录") || strings.Contains(msg, "验证码") {
		return nil, errors.New("教学平台要求身份验证，请切回登录窗口手动登录，完成后重新查询。未自动重试")
	}
	if r.Status < 200 || r.Status >= 300 || len(r.Body) == 0 || string(r.Body) == "null" || !json.Valid(r.Body) {
		g.pause = time.Now().Add(time.Minute)
		return nil, errors.New("平台响应异常，暂停 1 分钟")
	}
	rejected := env.Error != "" || (env.Code != nil && code != "00000" && code != "0" && code != "200")
	if payload != nil {
		flag := env.Status
		if path == selectPath {
			flag = env.Success
		}
		if flag != nil {
			rejected = rejected || !*flag
		} else if code != "00000" {
			rejected = true
		}
		if env.ErrorCode == "TIME_CONFLICT_CONFIRM" || env.NeedConfirm {
			return nil, errors.New("时间冲突，已停止，请在学校页面核对")
		}
	}
	if rejected {
		if msg == "" {
			msg = "平台未确认操作成功"
		}
		return nil, errors.New(msg)
	}
	if payload != nil {
		var d struct {
			NeedConfirm bool
			Data        struct{ NeedConfirm bool }
		}
		json.Unmarshal(env.Data, &d)
		if d.NeedConfirm || d.Data.NeedConfirm {
			return nil, errors.New("时间冲突，需要在学校页面确认")
		}
	}
	if len(env.Data) > 0 {
		return env.Data, nil
	}
	return r.Body, nil
}
func (g *gateway) list(path string) ([]Course, error) {
	data, err := g.request(path, nil)
	if err != nil {
		return nil, err
	}
	return rows(data)
}
func (g *gateway) capacity(ids []string) ([]Course, error) {
	cs, err := g.list(base + "-list/course-capacity?teachIds=" + url.QueryEscape(strings.Join(ids, ",")))
	for i := range cs {
		if cs[i].Capacity == nil {
			cs[i].Capacity = cs[i].Full
		}
		if cs[i].Chosen == nil {
			cs[i].Chosen = cs[i].Students
		}
	}
	return cs, err
}

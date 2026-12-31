package course

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"time"
)

const Address = "127.0.0.1:5186"

//go:embed index.html
var ui []byte

func Serve() error {
	b := &browserLink{}
	dir, err := os.UserConfigDir()
	if err != nil {
		return err
	}
	dir = filepath.Join(dir, "swjtu-cli")
	if err = os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	e := &Engine{link: b, selectOnPage: b.selectOnPage, dropOnPage: b.dropOnPage, gate: gateway{send: b.send}, file: filepath.Join(dir, "course-task.json")}
	if err = e.restore(); err != nil {
		return err
	}
	fmt.Println("选课工作台 http://" + Address + " · 保持窗口打开，退出将取消等待中的任务")
	return (&http.Server{Addr: Address, Handler: e, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, IdleTimeout: 30 * time.Second}).ListenAndServe()
}
func (e *Engine) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; frame-ancestors 'none'; base-uri 'none'")
	if r.Host != Address || (r.Header.Get("Origin") != "" && r.Header.Get("Origin") != "http://"+Address) {
		http.Error(w, "只允许本机同源请求", 403)
		return
	}
	if r.URL.Path == "/" && r.Method == "GET" {
		w.Header().Set("X-Course-Submit", "official-page")
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write(ui)
		return
	}
	if r.Method != "POST" || r.Header.Get("X-Course") != "1" {
		http.Error(w, "拒绝请求", 403)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	send := func(v any, err error) {
		if err != nil {
			w.WriteHeader(400)
			v = map[string]string{"error": err.Error()}
		}
		json.NewEncoder(w).Encode(v)
	}
	var p Plan
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 16384)).Decode(&p) != nil {
		send(nil, fmt.Errorf("无效的参数"))
		return
	}
	switch r.URL.Path {
	case "/session":
		s, _ := inspect("")
		send(s, nil)
		return
	case "/focus":
		err := FocusSession()
		send(true, err)
		return
	case "/state":
		send(e.snapshot(), nil)
		return
	case "/schedule", "/schedule-page":
		err := e.schedule(p)
		send(e.snapshot(), err)
		return
	case "/drop":
		err := e.drop(p)
		send(e.snapshot(), err)
		return
	case "/cancel":
		err := e.cancel()
		send(e.snapshot(), err)
		return
	case "/ack":
		e.mu.Lock()
		if e.state.Blocked == "" || p.Confirm != e.state.Blocked {
			e.mu.Unlock()
			send(nil, fmt.Errorf("请确认待核对的教学班号"))
			return
		}
		if err := e.clear(); err != nil {
			e.mu.Unlock()
			send(nil, fmt.Errorf("无法清除待核对记录"))
			return
		}
		e.log("用户已手动核对 " + p.Confirm)
		e.state.Blocked = ""
		e.state.Phase = "已手动核对"
		e.mu.Unlock()
		send(e.snapshot(), nil)
		return
	}
	if !e.busy.TryLock() {
		send(nil, fmt.Errorf("任务执行中，请稍后查询"))
		return
	}
	defer e.busy.Unlock()
	s := e.snapshot()
	if s.Phase == "执行中" || (s.Phase == "等待中" && time.Until(s.At) < time.Minute) {
		send(nil, fmt.Errorf("临近执行，已暂停额外查询"))
		return
	}
	g := &e.gate
	switch r.URL.Path {
	case "/status":
		send(g.status())
	case "/my":
		send(g.list(myPath))
	case "/list":
		page, _ := strconv.Atoi(r.URL.Query().Get("page"))
		if page < 1 || page > 1000 {
			page = 1
		}
		path := base + "-list/non-preferred-page?pageNum=" + strconv.Itoa(page) + "&pageSize=100"
		if r.URL.Query().Get("preferred") == "1" {
			path = base + "/preferred-list"
		}
		send(g.list(path))
	case "/capacity":
		if len(p.Choices) != 1 || !validID.MatchString(p.Choices[0].ID) {
			send(nil, fmt.Errorf("需要教学班号"))
			return
		}
		send(g.capacity(idsOf(p.Choices)))
	default:
		http.NotFound(w, r)
	}
}

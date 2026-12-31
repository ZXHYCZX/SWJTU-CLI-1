package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"strings"
	"swjtu-cli/internal/browser"
	"swjtu-cli/internal/course"
	"time"
)

func courseCommand(args []string) error {
	if len(args) == 0 || args[0] == "--help" || args[0] == "help" {
		fmt.Println(`选课工作台 · http://127.0.0.1:5186
  swjtu-cli course login                   切回已有独立窗口，未启动时打开登录页
  swjtu-cli course session                 查看本机窗口状态，不请求学校接口
  swjtu-cli course state / cancel          检查结果 / 取消等待中的任务
  swjtu-cli course serve                   启动本地服务，保持窗口打开
  swjtu-cli course status                  查看开放状态、学期和轮次
  swjtu-cli course list [--page 1] [--preferred]         查询课程
  swjtu-cli course my                      已选课程
  swjtu-cli course capacity B2187          查询余量
  swjtu-cli course grab B2187              输入班号确认，多个候选用英文逗号分隔
                                          实时选课请先在唯一的官网选课页查到目标班号
  可追加 --at YYYY-MM-DDTHH:MM:SS 按本机时间执行
  swjtu-cli course drop B2187              输入班号确认退课，不可撤销
                                          请先在官网打开「选课结果查询」并确认目标课程在列表中
  实际操作前请在本地调试端口 9222 对应的浏览器 登录教学平台。`)
		return nil
	}

	switch args[0] {
	case "session":
		if len(args) != 1 {
			return fmt.Errorf("session 不接受其他参数")
		}
		return course.PrintSession()
	case "login":
		if len(args) != 1 {
			return fmt.Errorf("login 不接受其他参数")
		}
		listener, err := net.Listen("tcp4", "127.0.0.1:9222")
		if err != nil {
			if err := course.FocusSession(); err != nil {
				return err
			}
			fmt.Println("已复用独立浏览器窗口，未刷新页面。")
			return nil
		}
		listener.Close()
		session, err := browser.New(browser.Options{CourseSession: true})
		if err != nil {
			return err
		}
		defer session.Close()
		fmt.Println("请在独立浏览器完成学校登录和二次验证。选课期间保持此窗口打开，结束后按回车关闭。")
		if _, err = session.Open("https://yhxt.swjtu.edu.cn/study/", 800*time.Millisecond); err != nil {
			return err
		}
		return waitForEnter()
	case "serve":
		if len(args) != 1 {
			return fmt.Errorf("serve 不接受其他参数")
		}
		return course.Serve()
	}
	path := args[0]
	p := course.Plan{}
	switch path {
	case "state", "status", "my", "cancel":
		if len(args) != 1 {
			return fmt.Errorf("此命令不需要参数")
		}
	case "list":
		fs := flag.NewFlagSet("list", flag.ContinueOnError)
		page := fs.Int("page", 1, "页码")
		preferred := fs.Bool("preferred", false, "优选班")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if fs.NArg() != 0 || *page < 1 {
			return fmt.Errorf("请检查页码")
		}
		path = fmt.Sprintf("list?page=%d", *page)
		if *preferred {
			path += "&preferred=1"
		}
	case "capacity", "grab":
		if len(args) < 2 {
			return fmt.Errorf("需要教学班号")
		}
		ids := strings.Split(strings.ToUpper(args[1]), ",")
		for _, id := range ids {
			p.Choices = append(p.Choices, course.Course{ID: strings.TrimSpace(id)})
		}
		if path == "capacity" {
			if len(args) != 2 || len(ids) != 1 {
				return fmt.Errorf("一次查询一个教学班")
			}
		} else {
			fs := flag.NewFlagSet("grab", flag.ContinueOnError)
			at := fs.String("at", "", "本机执行时间")
			code := fs.String("code", "", "课程代码")
			class := fs.Int("class-id", 0, "教学班序号")
			if err := fs.Parse(args[2:]); err != nil {
				return err
			}
			if fs.NArg() != 0 || (len(ids) > 1 && (*code != "" || *class != 0)) {
				return fmt.Errorf("多门候选请通过工作台配置课程参数")
			}
			p.Choices[0].Code = *code
			p.Choices[0].Class = *class
			when := "立即执行"
			if *at != "" {
				t, err := time.ParseInLocation("2006-01-02T15:04:05", *at, time.Local)
				if err != nil {
					return err
				}
				p.At = t
				when = t.Format("2006-01-02 15:04:05")
			}
			stat, err := os.Stdin.Stat()
			if err != nil || stat.Mode()&os.ModeCharDevice == 0 {
				return fmt.Errorf("真实选课需要互动确认")
			}
			fmt.Printf("真实选课 · %s · %s · 执行时自动识别，预选只申请第一志愿，实时才按余量递补。输入完整班号列表确认，回车取消 > ", when, strings.Join(ids, ","))
			line, err := bufio.NewReader(os.Stdin).ReadString('\n')
			if err != nil || strings.TrimSpace(line) == "" {
				return fmt.Errorf("已取消")
			}
			p.Confirm = strings.ToUpper(strings.TrimSpace(line))
			path = "schedule-page"
		}
	case "drop":
		if len(args) != 2 {
			return fmt.Errorf("drop 只需要一个教学班号")
		}
		id := strings.ToUpper(strings.TrimSpace(args[1]))
		if id == "" {
			return fmt.Errorf("需要教学班号")
		}
		p.Choices = append(p.Choices, course.Course{ID: id})
		stat, err := os.Stdin.Stat()
		if err != nil || stat.Mode()&os.ModeCharDevice == 0 {
			return fmt.Errorf("真实退课需要互动确认")
		}
		fmt.Printf("真实退课 · 立即执行 · 不可撤销 · 请确认官网停留在「选课结果查询」页。输入完整班号确认，回车取消 > ")
		line, err := bufio.NewReader(os.Stdin).ReadString('\n')
		if err != nil || strings.TrimSpace(line) == "" {
			return fmt.Errorf("已取消")
		}
		p.Confirm = strings.ToUpper(strings.TrimSpace(line))
		if p.Confirm != id {
			return fmt.Errorf("班号不一致，已取消")
		}
		path = "drop"
	default:
		return fmt.Errorf("请查看 course help")
	}
	data, _ := json.Marshal(p)
	req, err := http.NewRequest("POST", "http://"+course.Address+"/"+path, bytes.NewReader(data))
	if err != nil {
		return err
	}
	req.Header.Set("X-Course", "1")
	req.Header.Set("Content-Type", "application/json")
	timeout := 40 * time.Second
	if path == "drop" {
		timeout = 120 * time.Second
	}
	client := http.Client{Timeout: timeout, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("无法确认本机服务响应，请检查 course serve 和 course state，不要重复提交")
	}
	defer res.Body.Close()
	var body json.RawMessage
	if err = json.NewDecoder(res.Body).Decode(&body); err != nil {
		return err
	}
	if res.StatusCode != 200 {
		return fmt.Errorf("%s", body)
	}
	if path == "schedule-page" {
		fmt.Println("任务已创建，尚未确认选课成功。用 course state 核对结果。")
	}
	var pretty bytes.Buffer
	if err = json.Indent(&pretty, body, "", "  "); err != nil {
		return err
	}
	fmt.Println(pretty.String())
	return nil
}

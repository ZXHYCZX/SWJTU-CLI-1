package course

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"swjtu-cli/internal/browser"
)

const debugURL = "http://127.0.0.1:9222"

var localBrowser = http.Client{Timeout: 2 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

type browserTab struct{ ID, Type, URL string }
type SessionInfo struct {
	State   string `json:"state"`
	Message string `json:"message"`
	id      string
}

func chooseTab(tabs []browserTab, bound string) SessionInfo {
	var study, login []string
	for _, t := range tabs {
		if t.Type != "page" || t.ID == "" {
			continue
		}
		switch {
		case strings.HasPrefix(t.URL, origin+"/study/login"), strings.HasPrefix(t.URL, "https://") && browser.LooksLikeCASLogin(t.URL):
			login = append(login, t.ID)
		case strings.HasPrefix(t.URL, origin+"/study/"):
			study = append(study, t.ID)
		}
	}
	connected := func(id string) SessionInfo {
		return SessionInfo{"connected", "已连接独立窗口，登录有效性以平台查询为准", id}
	}
	for _, id := range study {
		if id == bound {
			return connected(id)
		}
	}
	if len(study) == 1 {
		return connected(study[0])
	}
	if len(study) > 1 {
		return SessionInfo{"multiple", "发现多个教学平台标签页，请只保留要使用的一个", ""}
	}
	if len(login) > 0 {
		return SessionInfo{"login", "请在独立窗口完成学校登录和二次验证", login[0]}
	}
	return SessionInfo{"missing", "请在独立窗口打开扬华学堂教学服务平台", ""}
}
func inspect(bound string) (SessionInfo, bool) {
	res, err := localBrowser.Get(debugURL + "/json/list")
	if err != nil {
		return SessionInfo{"offline", "未连接独立窗口，请运行 course login 或双击 Start.cmd", ""}, false
	}
	defer res.Body.Close()
	var tabs []browserTab
	if res.StatusCode != 200 || json.NewDecoder(res.Body).Decode(&tabs) != nil {
		return SessionInfo{"unavailable", "本机浏览器端口不可用，请检查独立窗口", ""}, false
	}
	alive := false
	for _, t := range tabs {
		if t.ID == bound {
			alive = true
		}
	}
	return chooseTab(tabs, bound), alive
}

// Reuse an open tab without navigation, page reload or a new login request.
func FocusSession() error {
	s, _ := inspect("")
	if s.id == "" {
		return errors.New(s.Message)
	}
	res, err := localBrowser.Get(debugURL + "/json/activate/" + url.PathEscape(s.id))
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return errors.New("请切换到已打开的独立浏览器")
	}
	return nil
}

func PrintSession() error {
	s, _ := inspect("")
	return json.NewEncoder(os.Stdout).Encode(s)
}

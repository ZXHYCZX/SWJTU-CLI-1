package course

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/chromedp/cdproto/target"
	"github.com/chromedp/chromedp"
)

const yhxtHTTPBase = origin + "/yethan"
const casLoginURL = "https://cas.swjtu.edu.cn/authserver/login?service=https%3A%2F%2Fyhxt.swjtu.edu.cn%2Fyethan%2Fpublic%2Fcas%2Fweb%3Fredirect%3D%252Fstudy%252Fuser-login"

var directHTTPClient = &http.Client{
	Timeout: 20 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	},
}

// ytoken reads the current session token from the dedicated browser page. The
// token is not persisted; the browser remains the holder of the login session.
func (b *browserLink) ytoken() (string, error) {
	if err := b.connect(); err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(b.ctx, 10*time.Second)
	defer cancel()
	var token string
	const expr = `(document.cookie.split(';').map(x=>x.trim()).find(x=>x.startsWith('ytoken='))||'').slice(7)`
	if err := chromedp.Run(ctx, chromedp.Evaluate(expr, &token)); err != nil {
		return "", errors.New("读取登录会话失败，请切回登录窗口")
	}
	if token == "" {
		return "", errors.New("登录会话不存在，请完成登录后重试")
	}
	return token, nil
}

func chooseReloginTab(tabs []browserTab, prefer string) string {
	for _, t := range tabs {
		if t.Type == "page" && t.ID != "" && t.ID == prefer {
			return t.ID
		}
	}
	for _, t := range tabs {
		if t.Type == "page" && t.ID != "" && (strings.HasPrefix(t.URL, origin+"/") || strings.Contains(t.URL, "cas.swjtu.edu.cn")) {
			return t.ID
		}
	}
	for _, t := range tabs {
		if t.Type == "page" && t.ID != "" {
			return t.ID
		}
	}
	return ""
}

func reloginTargetID(prefer string) (string, error) {
	res, err := localBrowser.Get(debugURL + "/json/list")
	if err != nil {
		return "", errors.New("未连接独立窗口，请运行 course login")
	}
	defer res.Body.Close()
	var tabs []browserTab
	if res.StatusCode != 200 || json.NewDecoder(res.Body).Decode(&tabs) != nil {
		return "", errors.New("本机浏览器端口不可用")
	}
	id := chooseReloginTab(tabs, prefer)
	if id == "" {
		return "", errors.New("未找到独立窗口标签页")
	}
	return id, nil
}

// bindContext binds this browserLink to the target tab, reusing the existing
// chromedp context when possible. During a pinned write task it never switches
// to a different tab.
func (b *browserLink) bindContext(id string) (context.Context, error) {
	if b.id == id && b.ctx != nil && b.ctx.Err() == nil {
		return b.ctx, nil
	}
	if b.pinned && b.id != "" && b.id != id {
		return nil, errors.New("执行期间登录窗口发生变化，已停止。请核对后重新确认任务")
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
		return nil, errors.New(loginHint)
	}
	return ctx, nil
}

func isAuthFailure(status int, body []byte) bool {
	if status == http.StatusUnauthorized {
		return true
	}
	if status >= 300 && status < 400 {
		return true
	}
	var env struct {
		Code                any
		Message, Msg, Error string
	}
	if json.Unmarshal(body, &env) != nil {
		return false
	}
	code := fmt.Sprint(env.Code)
	if code == "401" || code == "A0230" {
		return true
	}
	msg := env.Message + env.Msg + env.Error
	return strings.Contains(msg, "未认证") || strings.Contains(msg, "请先登录") ||
		strings.Contains(msg, "重新登录") || strings.Contains(msg, "未登录") || strings.Contains(msg, "登录失效")
}

// relogin renews ytoken through the CAS SSO session (CASTGC) without asking for
// a password or QR code. The dedicated browser tab is navigated to the CAS
// service URL, which redirects back to yhxt and writes a fresh ytoken cookie.
func (b *browserLink) relogin() error {
	b.reloginMu.Lock()
	defer b.reloginMu.Unlock()
	id, err := reloginTargetID(b.id)
	if err != nil {
		return err
	}
	ctx, err := b.bindContext(id)
	if err != nil {
		return err
	}
	actx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	_ = chromedp.Run(actx, chromedp.Navigate(casLoginURL))
	const stateExpr = `JSON.stringify({href:location.href, hasToken:document.cookie.split(';').map(x=>x.trim()).some(x=>x.startsWith('ytoken=')&&x.length>7)})`
	deadline := time.Now().Add(15 * time.Second)
	var onCAS time.Time
	for time.Now().Before(deadline) {
		time.Sleep(500 * time.Millisecond)
		var raw string
		if err := chromedp.Run(actx, chromedp.Evaluate(stateExpr, &raw)); err != nil {
			continue
		}
		var st struct {
			Href     string `json:"href"`
			HasToken bool   `json:"hasToken"`
		}
		if json.Unmarshal([]byte(raw), &st) != nil {
			continue
		}
		if strings.Contains(st.Href, "reAuthCheck") || strings.Contains(st.Href, "reAuthLoginView") {
			return errors.New("CAS 需要多因子认证，请手动登录")
		}
		if strings.HasPrefix(st.Href, "https://cas.swjtu.edu.cn/") {
			if onCAS.IsZero() {
				onCAS = time.Now()
			} else if time.Since(onCAS) > 4*time.Second {
				return errors.New("CAS 会话已过期，请手动登录")
			}
			continue
		}
		onCAS = time.Time{}
		if strings.HasPrefix(st.Href, origin+"/") && !strings.Contains(st.Href, "/study/cas-login") && st.HasToken {
			if _, err := b.ytoken(); err == nil {
				return nil
			}
		}
	}
	return errors.New("自动续登超时，请手动登录")
}

// sendDirect encrypts the request payload with SM2 ("_j") and sends it directly
// to the teaching platform, mirroring the frontend axios interceptor. On an
// explicit login failure it tries CAS SSO renewal once and resends the request.
func (b *browserLink) sendDirect(method, path string, body any) (reply, error) {
	return b.sendDirectAttempt(method, path, body, true)
}

func (b *browserLink) sendDirectAttempt(method, path string, body any, allowRelogin bool) (reply, error) {
	m := strings.ToUpper(strings.TrimSpace(method))
	if m == "" {
		m = http.MethodGet
	}
	cleanPath, payload, err := directPayload(m, path, body)
	if err != nil {
		return reply{Local: "请求参数错误：" + err.Error()}, nil
	}
	j, err := yhxtEncryptDO(payload)
	if err != nil {
		return reply{Local: "请求加密失败：" + err.Error()}, nil
	}
	token, err := b.ytoken()
	if err != nil {
		if allowRelogin && b.relogin() == nil {
			return b.sendDirectAttempt(method, path, body, false)
		}
		return reply{Local: err.Error()}, nil
	}
	targetURL := yhxtHTTPBase + cleanPath
	var reqBody io.Reader
	if m == http.MethodGet {
		sep := "?"
		if strings.Contains(targetURL, "?") {
			sep = "&"
		}
		targetURL += sep + "_j=" + url.QueryEscape(j)
	} else {
		raw, err := json.Marshal(map[string]string{"_j": j})
		if err != nil {
			return reply{Local: "请求编码失败"}, nil
		}
		reqBody = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(m, targetURL, reqBody)
	if err != nil {
		return reply{}, err
	}
	req.Header.Set("Accept", "application/json, text/plain, */*")
	req.Header.Set("Accept-Language", "zh-CN,zh;q=0.9")
	req.Header.Set("User-Agent", "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/159.0.0.0 Safari/537.36")
	req.Header.Set("Referer", origin+"/study/teach/selection/noclass")
	req.Header.Set("ytoken", token)
	if m != http.MethodGet {
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", origin)
	}
	resp, err := directHTTPClient.Do(req)
	if err != nil {
		return reply{}, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return reply{}, err
	}
	if allowRelogin && isAuthFailure(resp.StatusCode, raw) && b.relogin() == nil {
		return b.sendDirectAttempt(method, path, body, false)
	}
	return reply{
		Status: resp.StatusCode,
		Retry:  resp.Header.Get("Retry-After"),
		Body:   json.RawMessage(raw),
	}, nil
}

package course

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/chromedp/chromedp"
)

const yhxtHTTPBase = origin + "/yethan"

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

// sendDirect encrypts the request payload with SM2 ("_j") and sends it directly
// to the teaching platform, mirroring the frontend axios interceptor.
func (b *browserLink) sendDirect(method, path string, body any) (reply, error) {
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
		return reply{Local: err.Error()}, nil
	}
	target := yhxtHTTPBase + cleanPath
	var reqBody io.Reader
	if m == http.MethodGet {
		sep := "?"
		if strings.Contains(target, "?") {
			sep = "&"
		}
		target += sep + "_j=" + url.QueryEscape(j)
	} else {
		raw, err := json.Marshal(map[string]string{"_j": j})
		if err != nil {
			return reply{Local: "请求编码失败"}, nil
		}
		reqBody = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(m, target, reqBody)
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
	return reply{
		Status: resp.StatusCode,
		Retry:  resp.Header.Get("Retry-After"),
		Body:   json.RawMessage(raw),
	}, nil
}

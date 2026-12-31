package course

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"time"

	"github.com/chromedp/cdproto/page"
	"github.com/chromedp/chromedp"
)

//go:embed evaluation.js
var evaluationScript string

// Evaluate is a one-shot CLI command. Keep the user's existing browser tab open.
func Evaluate(action string) error {
	if action != "status" && action != "open" && action != "stop" {
		return errors.New("用法：swjtu-cli eval [status|open|stop]")
	}
	b := &browserLink{}
	if err := b.connect(); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(b.ctx, 18*time.Second)
	defer cancel()
	var route string
	if err := chromedp.Run(ctx, chromedp.Evaluate("location.origin+location.pathname", &route)); err != nil {
		return errors.New("无法读取当前页面")
	}
	const prefix = origin + "/study/teach/evaluation/stu-evaluation-"
	if action == "open" && route != prefix+"paper" && route != prefix+"course" {
		if err := chromedp.Run(ctx, chromedp.Navigate(prefix+"course"), chromedp.WaitVisible("body", chromedp.ByQuery)); err != nil {
			return errors.New("打开课程评价列表失败，请先登录")
		}
	}
	if action == "open" {
		if err := chromedp.Run(ctx, page.BringToFront()); err != nil {
			return err
		}
	}
	var result struct{ Message, Error string }
	if err := chromedp.Run(ctx, chromedp.Evaluate("("+evaluationScript+")("+fmt.Sprintf("%q", action)+")", &result)); err != nil {
		return fmt.Errorf("评价助手启动失败：%w", err)
	}
	if result.Error != "" {
		return errors.New(result.Error)
	}
	fmt.Println(result.Message)
	return nil
}

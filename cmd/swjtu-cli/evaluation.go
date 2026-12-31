package main

import (
	"fmt"
	"swjtu-cli/internal/course"
)

func evaluationCommand(args []string) error {
	if len(args) > 1 {
		return fmt.Errorf("用法：swjtu-cli eval [login|status|open|stop]")
	}
	action := "open"
	if len(args) == 1 {
		action = args[0]
	}
	switch action {
	case "help", "--help", "-h":
		fmt.Println("swjtu-cli eval login   启动独立浏览器，手动登录后保持窗口打开\nswjtu-cli eval status  只读查看当前问卷进度或列表\nswjtu-cli eval open    打开课程评价助手，选择评分和评语（默认手动提交）\nswjtu-cli eval stop    停止后续填写，不撤回已提交问卷")
		return nil
	case "login":
		return courseCommand([]string{"login"})
	}
	return course.Evaluate(action)
}

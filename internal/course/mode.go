package course

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
)

const (
	configPath  = "/register/course-choose-overview/getParameters"
	selectPath  = "/register/course-selection/select"
	application = "application"
	realtime    = "realtime"
	// Opening, configuration, identity, enrolled courses, capacity, write, verification.
	executionBudget = 7
)

type selectionStatus struct {
	Open  bool   `json:"open"`
	Mode  string `json:"mode"`
	Label string `json:"label"`
	Term  string `json:"termId"`
	Name  string `json:"termName"`
	Start string `json:"start"`
	End   string `json:"end"`
}

func (g *gateway) status() (selectionStatus, error) {
	var s selectionStatus
	raw, err := g.request(base+"/check-choose-time", nil)
	if err != nil {
		return s, err
	}
	switch string(raw) {
	case "false":
		s.Label = "选课未开放"
		return s, nil
	case "true":
	default:
		return s, errors.New("无法确认开放状态")
	}
	data, err := g.request(configPath, nil)
	if err != nil {
		return s, err
	}
	var params struct {
		CourseSelectionSysConfig struct {
			CourseMode, CourseTermID                             any
			CourseTermName, WebCourseBeginTime, WebCourseEndTime string
		}
	}
	if json.Unmarshal(data, &params) != nil {
		return s, errors.New("无法读取选课配置")
	}
	c := params.CourseSelectionSysConfig
	s.Term = fmt.Sprint(c.CourseTermID)
	if !validID.MatchString(s.Term) {
		return s, errors.New("未识别选课学期，已停止")
	}
	switch strings.ToLower(fmt.Sprint(c.CourseMode)) {
	case "2", application:
		s.Mode, s.Label = application, "预选申请"
	case "1", realtime:
		s.Mode, s.Label = realtime, "实时选课"
	default:
		return s, errors.New("未知选课模式，已停止，请核对学校页面")
	}
	s.Open = true
	s.Name, s.Start, s.End = c.CourseTermName, c.WebCourseBeginTime, c.WebCourseEndTime
	return s, nil
}

func (s selectionStatus) submission(id string) (string, map[string]any, error) {
	if !s.Open || !validID.MatchString(s.Term) {
		return "", nil, errors.New("未确认学期和开放状态")
	}
	p := map[string]any{"teachId": id, "courseSelectionClient": "web", "ignoreTimeConflict": false}
	switch s.Mode {
	case application:
		p["applyAction"] = "add"
		p["chooseScore"] = 0
		return applyPath, p, nil
	case realtime:
		p["termId"] = s.Term
		return selectPath, p, nil
	default:
		return "", nil, errors.New("未知选课模式")
	}
}

// dropSubmission returns the direct API request for dropping a selected course.
// Realtime mode uses the course-selection drop endpoint; application mode uses
// the same withdrawal request as the official page's withdraw button.
func (s selectionStatus) dropSubmission(id string) (string, string, map[string]any, error) {
	if !s.Open || !validID.MatchString(s.Term) {
		return "", "", nil, errors.New("未确认学期和开放状态")
	}
	switch s.Mode {
	case realtime:
		return "POST", dropPath, map[string]any{
			"termId": s.Term, "teachId": id, "courseSelectionClient": "web",
		}, nil
	case application:
		return "DELETE", base + "-list/" + url.PathEscape(id), map[string]any{
			"courseSelectionClient": "web",
		}, nil
	default:
		return "", "", nil, errors.New("未知选课模式")
	}
}

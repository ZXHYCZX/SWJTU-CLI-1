package course

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"
)

// Only store identifiers and timing. Never replay a write after a crash.
type checkpoint struct {
	IDs     []string
	At      time.Time
	Pending string
	Action  string
}

func (e *Engine) save(c checkpoint) error {
	if e.file == "" {
		return nil
	}
	f, err := os.CreateTemp(filepath.Dir(e.file), "course-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	err = json.NewEncoder(f).Encode(c)
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), e.file)
}

func (e *Engine) clear() error {
	if e.file == "" {
		return nil
	}
	err := os.Remove(e.file)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

func (e *Engine) restore() error {
	data, err := os.ReadFile(e.file)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var c checkpoint
	invalid := errors.New("任务记录损坏，请先在学校平台核对结果")
	if json.Unmarshal(data, &c) != nil || len(c.IDs) == 0 || len(c.IDs) > 5 || c.At.IsZero() ||
		(c.Action != "" && c.Action != "drop") || (c.Action == "drop" && len(c.IDs) != 1) {
		return invalid
	}
	for _, id := range c.IDs {
		if !validID.MatchString(id) {
			return invalid
		}
		e.state.Choices = append(e.state.Choices, Course{ID: id})
	}
	e.state.At = c.At
	if c.Pending != "" {
		if find(e.state.Choices, c.Pending) == nil {
			return invalid
		}
		e.state.Blocked = c.Pending
		e.state.Phase = "待核对"
		if c.Action == "drop" {
			e.log("上次退课 " + c.Pending + " 时服务中断或结果未知，请先核对学校课表。未重发。")
		} else {
			e.log("上次提交 " + c.Pending + " 时服务中断或结果未知，请先核对学校课表。未重发。")
		}
	} else {
		e.state.Phase = "已中断"
		e.log("原任务已停止，请核对班号并重新设置时间。不会自动执行。")
	}
	return nil
}

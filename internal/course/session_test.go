package course

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestSessionChoice(t *testing.T) {
	first := browserTab{"first", "page", origin + "/study/dashboard"}
	second := browserTab{"second", "page", origin + "/study/teach"}
	login := browserTab{"login", "page", "https://cas.swjtu.edu.cn/authserver/login"}
	for _, tc := range []struct {
		tabs             []browserTab
		bound, state, id string
	}{
		{[]browserTab{first, second}, "first", "connected", "first"},
		{[]browserTab{first, second}, "", "multiple", ""},
		{[]browserTab{login}, "", "login", "login"},
		{[]browserTab{second}, "first", "connected", "second"},
		{[]browserTab{{"portal", "page", origin + "/"}, {"unrelated", "page", "https://example.org/study/dashboard"}}, "", "missing", ""},
	} {
		s := chooseTab(tc.tabs, tc.bound)
		if s.State != tc.state || s.id != tc.id {
			t.Fatal(s)
		}
		data, _ := json.Marshal(s)
		if strings.Contains(string(data), "first") || strings.Contains(string(data), "https://") {
			t.Fatal("leaked tab details")
		}
	}
}

type mockBrowser func(*http.Request) (*http.Response, error)

func (m mockBrowser) RoundTrip(r *http.Request) (*http.Response, error) { return m(r) }

func TestReuseAndPin(t *testing.T) {
	old := localBrowser.Transport
	t.Cleanup(func() { localBrowser.Transport = old })
	id := "original"
	calls := []string{}
	localBrowser.Transport = mockBrowser(func(r *http.Request) (*http.Response, error) {
		calls = append(calls, r.URL.Path)
		raw, _ := json.Marshal([]browserTab{{id, "page", origin + "/study/dashboard"}})
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(string(raw)))}, nil
	})
	if err := FocusSession(); err != nil || strings.Join(calls, ",") != "/json/list,/json/activate/original" {
		t.Fatal(calls, err)
	}
	link := &browserLink{ctx: context.Background(), id: id, pinned: true}
	if err := link.connect(); err != nil {
		t.Fatal(err)
	}
	id = "replacement"
	if err := link.connect(); err == nil {
		t.Fatal("changed tab during submission")
	}
}

func TestManualLoginRecovery(t *testing.T) {
	calls := 0
	g := gateway{send: func(string, string, any) (reply, error) {
		calls++
		switch calls {
		case 1:
			return reply{Local: "no-session"}, nil
		case 2:
			return reply{Status: 401}, nil
		default:
			return reply{Status: 200, Body: json.RawMessage("true")}, nil
		}
	}}
	if _, err := g.request(applyPath, Course{ID: "A"}); !errors.Is(err, errNotSent) || !g.nextWrite.IsZero() || len(g.recent) != 0 {
		t.Fatal(err)
	}
	if _, err := g.request(myPath, nil); err == nil || calls != 2 {
		t.Fatal("authentication failure retried or ignored")
	}
	if _, err := g.request(myPath, nil); err != nil || calls != 3 {
		t.Fatal("manual recovery failed", err)
	}
}

package course

import "testing"

func TestIsAuthFailure(t *testing.T) {
	for _, tc := range []struct {
		status int
		body   string
		want   bool
	}{
		{401, ``, true},
		{302, ``, true},
		{200, `{"code":"A0230","message":"x"}`, true},
		{200, `{"code":"401"}`, true},
		{200, `{"code":"00000","message":"未认证，请先登录"}`, true},
		{200, `{"code":"00000","message":"请重新登录"}`, true},
		{200, `{"code":"00000","data":[]}`, false},
		{200, `not-json`, false},
		{500, `{"code":"500","message":"error"}`, false},
	} {
		if got := isAuthFailure(tc.status, []byte(tc.body)); got != tc.want {
			t.Fatalf("isAuthFailure(%d, %q) = %v, want %v", tc.status, tc.body, got, tc.want)
		}
	}
}

func TestChooseReloginTab(t *testing.T) {
	tabs := []browserTab{
		{"bg", "background_page", origin + "/x"},
		{"blank", "page", "chrome://newtab"},
		{"cas", "page", "https://cas.swjtu.edu.cn/authserver/login"},
		{"study", "page", origin + "/study/dashboard"},
	}
	if got := chooseReloginTab(tabs, ""); got != "cas" {
		t.Fatalf("preferred relogin tab = %q", got)
	}
	if got := chooseReloginTab(tabs, "study"); got != "study" {
		t.Fatalf("bound tab should win: %q", got)
	}
	if got := chooseReloginTab([]browserTab{{"b", "page", "chrome://newtab"}}, ""); got != "b" {
		t.Fatalf("fallback page tab = %q", got)
	}
	if got := chooseReloginTab([]browserTab{{"x", "background_page", origin}}, ""); got != "" {
		t.Fatalf("non-page tab chosen: %q", got)
	}
}

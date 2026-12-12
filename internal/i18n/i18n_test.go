package i18n

import (
	"net/http/httptest"
	"testing"
)

func TestT(t *testing.T) {
	Add(map[string]string{
		"Test user not found":         "测试用户不存在",
		"Couldn't create test %s: %s": "测试创建 %s 失败：%s",
		"Test %s failed":              "测试%s失败",
		"%[2]s first, %[1]d of them":  "测试 %[1]s 个，%[2]s 在先",
		"test name":                   "测试名字",
	})
	for _, c := range [][2]string{
		{"Test user not found", "测试用户不存在"},
		{"Couldn't create test a: Test user not found", "测试创建 a 失败：测试用户不存在"},
		{"Couldn't create test test name: exit 1", "测试创建 测试名字 失败：exit 1"},
		{"b first, 3 of them", "测试 3 个，b 在先"},
		{"Not registered", "Not registered"},
		{"已经是中文", "已经是中文"},
		{"Test user not found\nTest user not found", "测试用户不存在\n测试用户不存在"},
		{"Test user not found; test name", "测试用户不存在；测试名字"},
		{"Test user not found.", "测试用户不存在。"},
		{"Test user not found; not registered", "Test user not found; not registered"},
	} {
		if got := T(Zh, c[0]); got != c[1] {
			t.Errorf("T(%q) = %q, want %q", c[0], got, c[1])
		}
	}
	if got := T(En, "Test user not found"); got != "Test user not found" {
		t.Errorf("en changed: %q", got)
	}
}

func TestLang(t *testing.T) {
	for _, c := range [][2]string{{"", Zh}, {"zh-CN,zh;q=0.9", Zh}, {"en-US,en;q=0.9", En}, {"de", En}, {"zh-TW", Zh}} {
		r := httptest.NewRequest("GET", "/", nil)
		r.Header.Set("Accept-Language", c[0])
		if got := Lang(r); got != c[1] {
			t.Errorf("Lang(%q) = %q", c[0], got)
		}
	}
	r := httptest.NewRequest("GET", "/", nil)
	r.Header.Set("Accept-Language", "zh")
	r.Header.Set("Cookie", Cookie+"=en")
	if Lang(r) != En {
		t.Error("cookie ignored")
	}
}

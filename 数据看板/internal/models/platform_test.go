package models

import "testing"

func TestPlatformName(t *testing.T) {
	for code, want := range map[string]string{
		"119": "黄芽短剧(App)", "131": "黄芽短剧 PC 站", "028": "蜜桃短剧",
		"116": "FAN剧", "072": "拼好片", "073": "毛豆AI短剧", "123": "青楼AI",
		"101": "艳遇", "092": "porncn", "046": "046", "": "",
	} {
		if got := PlatformName(code); got != want {
			t.Errorf("%q: got %q, want %q", code, got, want)
		}
	}
}

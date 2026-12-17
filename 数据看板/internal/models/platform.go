package models

// PlatformName preserves unknown codes rather than assigning an unconfirmed name.
func PlatformName(code string) string {
	names := map[string]string{
		"119": "黄芽短剧(App)",
		"131": "黄芽短剧 PC 站",
		"028": "蜜桃短剧",
		"116": "FAN剧",
		"072": "拼好片",
		"073": "毛豆AI短剧",
		"123": "青楼AI",
		"101": "艳遇",
		"092": "porncn",
		"046": "草榴短",
		"078": "红果短剧",
	}
	if name, ok := names[code]; ok {
		return name
	}
	return code
}

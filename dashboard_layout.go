package main

// All rectangles are absolute, in logical points, measured from the top left.
// AppKit reads this description once when the window opens. Win32 scales the
// same coordinates to the monitor's DPI and uses its native title bar.
type frame struct{ X, Y, W, H int }

type dashboardButton struct {
	ID           int
	Text, Symbol string
	Frame        frame
}

type dashboardLayout struct {
	Window, Icon, Title, Version                                         frame
	Chat, ChatBadge, ChatTitle, Summary                                  frame
	GPT, Model, Picker, Fix, ModelHint, Gemini, Protocol                 frame
	Images, ImageBadge, ImageTitle, Mode, Tip, Consent, Segments, Notice frame
	ChatText, ImageText, ProtocolText, ConsentText, FixText              string
	RowLabels, Choices                                                   [3]string
	Buttons                                                              []dashboardButton
}

var desktopLayout = dashboardLayout{
	Window: frame{0, 0, 684, 685},
	Icon:   frame{20, 33, 60, 60}, Title: frame{88, 36, 254, 35}, Version: frame{89, 69, 260, 22},

	Chat: frame{26, 106, 632, 264}, ChatBadge: frame{523, 124, 108, 28},
	ChatText: "对话代理", ChatTitle: frame{50, 124, 370, 26}, Summary: frame{50, 156, 585, 22},
	RowLabels: [3]string{"GPT", "GPT 模型", "Gemini"},
	GPT:       frame{50, 182, 458, 37}, Model: frame{50, 226, 458, 37}, Gemini: frame{50, 270, 458, 37},
	Picker: frame{126, 231, 166, 27}, Fix: frame{305, 233, 86, 23}, FixText: "固定使用",
	ModelHint: frame{389, 236, 106, 20},
	Protocol:  frame{50, 324, 410, 23}, ProtocolText: "GPT 开启 Responses，Gemini 关闭。两者都关闭自定义协议。",

	Images: frame{26, 385, 632, 231}, ImageBadge: frame{523, 403, 108, 28},
	ImageText: "生图 MCP", ImageTitle: frame{50, 403, 160, 26},
	Mode: frame{50, 436, 448, 21}, Tip: frame{50, 461, 585, 21},
	Consent: frame{50, 504, 91, 24}, ConsentText: "生图确认",
	Segments: frame{143, 496, 491, 37}, Choices: [3]string{"每次确认", "本次免确认", "始终免确认"},
	Notice: frame{28, 630, 493, 41},

	Buttons: []dashboardButton{
		{updateID, "检查并更新", "arrow.triangle.2.circlepath", frame{359, 45, 119, 38}},
		{launchID, "打开 WorkBuddy", "arrow.up.right", frame{488, 45, 170, 38}},
		{addressID, "复制地址", "doc.on.doc", frame{522, 182, 110, 37}},
		{copyModelID, "复制模型", "doc.on.doc", frame{522, 226, 110, 37}},
		{geminiAddressID, "复制地址", "doc.on.doc", frame{522, 270, 110, 37}},
		{copyFlashID, "复制 Gemini 示例模型", "doc.on.doc", frame{470, 317, 162, 34}},
		{openaiPromptID, "复制 GPT 指令", "doc.on.doc", frame{212, 401, 132, 32}},
		{geminiPromptID, "复制 Nano Banana 指令", "doc.on.doc", frame{344, 401, 175, 32}},
		{sourcesID, "密钥来源", "key", frame{508, 434, 126, 26}},
		{connectID, "检查配置", "checkmark.circle", frame{50, 553, 127, 38}},
		{configID, "复制配置", "doc.on.doc", frame{187, 553, 127, 38}},
		{shareID, "关闭复用", "key", frame{324, 553, 127, 38}},
		{folderID, "打开图片文件夹", "folder", frame{461, 553, 171, 38}},
		{testID, "检测网络", "network", frame{535, 632, 123, 36}},
	},
}

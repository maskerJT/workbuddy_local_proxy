package main

// Copyable examples only. WorkBuddy selects the Gemini chat model.
const (
	geminiExample     = "gemini-3.8-flash"
	toolPrefix        = "请先查找已启用的 openai-images 工具，然后只调用一次 "
	toolSuffix        = " 生成一张图片并返回保存路径。不要改用其他工具或内置 ImageGen，不要自动重试。工具不可用时请直接告诉我。图片描述："
	imageInstruction  = toolPrefix + "openai_generate_image" + toolSuffix
	geminiInstruction = toolPrefix + "gemini_generate_image" + toolSuffix
)

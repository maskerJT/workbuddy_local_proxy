package main

import (
	"path/filepath"

	"workbuddy_local_proxy/internal/connector"
	"workbuddy_local_proxy/internal/images"
)

// Native pickers receive only display strings and indices. A model name
// identifies a choice for the user, never the credential or its fingerprint.
type sourceOptions struct {
	Title, Detail, OpenAILabel, GoogleLabel, Save, Cancel string
	OpenAI, Google                                        []string
	OpenAIIndex, GoogleIndex                              int
}

func (a *dashboardController) disableSharing() {
	if err := a.session.DisableSharing(); err != nil {
		a.notice = "未能撤销授权，请检查偏好设置权限并重试。"
		return
	}
	a.notice = "已撤销两家模型授权并关闭本次对话复用。"
}

func sourceLabels(items []images.Source) ([]string, int) {
	names := []string{"通过代理对话复用"}
	selected := 0
	for i := 1; i < len(items); i++ {
		names = append(names, items[i].Name)
		if items[i].Selected {
			selected = i
		}
	}
	return names, selected
}

func (a *dashboardController) configureSources(home string, profile connector.Profile, confirm confirmAction, pick func(sourceOptions) (int, int, bool)) {
	if profile == connector.Unknown {
		profile = connector.Detect(home)
	}
	if profile.RelativePath() == "" {
		a.notice = "请先在 WorkBuddy 保存模型，并核对「接入生图」中的配置目录。"
		return
	}
	file := filepath.Join(filepath.Dir(profile.RelativePath()), "models.json")
	a.notice = "未更改密钥来源。"
	if !confirm("查看 WorkBuddy 模型以选择生图密钥？", "只读当前用户的 "+file+"，在本机匹配 Google 和 OpenAI 模型。不会显示或另存密钥。下一步可分开选择，保存后才授权生图使用。", "查看模型") {
		return
	}
	openai, google, err := a.session.Sources(home, profile)
	if err != nil {
		a.notice = "无法读取 " + file + "。可点「关闭复用」撤销授权。"
		return
	}
	if len(openai)+len(google) == 2 {
		a.notice = "没有符合条件的模型。核对官方或本机地址、模型名和密钥，避免同名。"
		return
	}
	o := sourceOptions{
		Title: "生图密钥来源", OpenAILabel: "OpenAI · GPT Image", GoogleLabel: "Google · Nano Banana", Save: "保存授权", Cancel: "取消",
		Detail: "选择模型后，生图时直接使用它的密钥，可能产生 API 费用。桌面运行时遵循当前生图确认设置。退出后仍可生图，每次需确认。选回对话复用可撤销对应授权。",
	}
	if a.session.Confirmation() != images.AskEveryTime {
		o.Detail += " 当前桌面已开启免确认。"
	}
	o.OpenAI, o.OpenAIIndex = sourceLabels(openai)
	o.Google, o.GoogleIndex = sourceLabels(google)
	if (a.session.Mode() == images.Configured && o.OpenAIIndex == 0) || (a.session.GeminiMode() == images.Configured && o.GoogleIndex == 0) || a.session.Mode() == images.Unavailable || a.session.GeminiMode() == images.Unavailable {
		o.Detail += " 原授权未匹配时，保存将按新选择替换。"
	}
	i, j, ok := pick(o)
	if !ok || i < 0 || j < 0 || i >= len(openai) || j >= len(google) {
		return
	}
	if err := a.session.SetSources(home, openai[i], google[j]); err != nil {
		a.notice = "保存失败，请核对模型和偏好设置权限后重试。"
		return
	}
	a.notice = "已保存。已授权的模型可直接生图，无需先对话。"
	if i+j == 0 {
		a.notice = "已撤销模型授权，改用通过代理成功对话后的密钥。"
	}
}

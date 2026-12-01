package main

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"pi.desktop/internal/model"
)

func (d *desktop) piModelSettings(c *ui.Context, p palette, s *settingsState) {
	v := d.current()

	section(c, p, tr("默认模型"), tr("选择当前会话并持久化为 Pi 全局默认模型（写入 ~/.pi/agent/settings.json）"), func() {
		ui.Row(c).FillWidth().Padding(4, 0, 8, 0).Children(func() {
			ui.Row(c).Grow(1).Height(32).Padding(0, 10).Gap(7).Radius(7).Background(p.Active).Children(func() {
				icon(c, "Search", 13, p.Text3)
				ui.TextInput(c, &s.ModelQuery).Label(tr("搜索模型")).Placeholder(tr("搜索已配置鉴权的模型…")).Grow(1).Basis(0).MinWidth(0).Height(30).Padding(0).
					Background(ui.Transparent).Border(0, ui.Transparent).FontSize(p.font(fontSmall))
			})
		})

		query := strings.ToLower(strings.TrimSpace(s.ModelQuery))
		var matches []model.Model
		for _, m := range d.models {
			if !m.Available && query == "" {
				continue
			}
			if query != "" {
				hay := strings.ToLower(m.ID + " " + m.Name + " " + m.Provider)
				if !strings.Contains(hay, query) {
					continue
				}
			}
			matches = append(matches, m)
			if len(matches) >= 30 {
				break
			}
		}

		if len(matches) == 0 {
			empty(c, p, tr("暂无可用模型，请先在“Provider 鉴权”中配置 API Key 或完成 OAuth 登录。"))
			if button(c, p, tr("前往配置 Provider 鉴权"), "ShieldCheck", true).Margin(8, 0, 0, 0).Clicked() {
				s.Tab = "providers"
			}
		} else {
			ui.Scroll(c).FillWidth().MaxHeight(240).Children(func() {
				ui.Column(c).FillWidth().Gap(4).Children(func() {
					for _, m := range matches {
						selected := m.ID == v.State.Model
						row := ui.ButtonBase(c.Key("set-model-"+m.ID)).Label(m.ID).FillWidth().Height(44).Padding(0, 10).Gap(10).Radius(8).Justify(ui.Start).Disabled(!m.Available).Transition(fastMotion)
						if selected {
							row.Background(p.Active)
						} else if row.Hovered() {
							row.Background(p.Hover)
						}
						row.Children(func() {
							ui.Column(c).Grow(1).Basis(0).MinWidth(0).Gap(1).Children(func() {
								name := m.Name
								if name == "" {
									name = m.ModelID
								}
								ui.Text(c, name).SingleLine().FontSize(p.font(fontBody)).FontWeight(550).TextColor(p.Text)
								detail := fmt.Sprintf("%s · %s", m.Provider, m.ModelID)
								if !m.Available {
									detail += tr(" · 未配置鉴权")
								}
								muted(c, p, detail).SingleLine().Font(monoFont).FontSize(p.font(fontCaption))
							})
							if m.SupportsEffort {
								badge(c, p, tr("思考"), p.AccentText, p.AccentSoft)
							}
							if selected {
								icon(c, "Check", 15, p.Accent)
							}
						})
						if row.Clicked() {
							d.changeStateFor(v, "setModel", map[string]any{"model": m.ID, "persist": true})
						}
					}
				})
			})
		}
	})

	effortDescription := tr("控制 Pi 推理模型的默认思考深度（同步保存到全局配置）。")
	if len(v.State.AvailableEfforts) < 2 {
		effortDescription = tr("当前选中的模型不支持调整思考强度。")
	}
	section(c, p, tr("思考强度"), effortDescription, func() {
		defaultLevel := v.State.DefaultEffort
		ui.Text(c, trf("当前会话 %s", effortLabel(v.State.Effort))).FontSize(p.font(fontSmall)).TextColor(p.Text2)
		ui.Text(c, trf("全局默认 %s", effortLabel(defaultLevel))).FontSize(p.font(fontSmall)).TextColor(p.Text2)
		effortSlider(c, p, defaultLevel, v.State.AvailableEfforts, func(value string) {
			v.State.DefaultEffort = value
			d.changeStateFor(v, "setThinkingLevel", map[string]any{"level": value, "persist": true})
		})
	})

	section(c, p, tr("上下文与消息队列"), tr("对应 Pi 的自动压缩与运行中消息投递策略"), func() {
		autoCompact := v.State.AutoCompaction
		settingsRow(c, p, tr("自动压缩上下文"), tr("上下文接近窗口上限时由 Pi 自动摘要归档较早回合"), func() {
			if toggle(c, p, &autoCompact, tr("自动压缩上下文")).Changed() {
				d.changeStateFor(v, "setAutoCompaction", map[string]any{"enabled": autoCompact})
			}
		})
		steerMode := v.State.SteeringMode
		if steerMode == "" {
			steerMode = "one-at-a-time"
		}
		settingsRow(c, p, tr("Steer 投递策略"), tr("运行中多条引导消息是一次逐条还是合并投递"), func() {
			segmented(c, p, tr("Steer 策略"), steerMode, [][2]string{{"one-at-a-time", "逐条"}, {"all", "全部合并"}}, func(val string) {
				d.changeStateFor(v, "setQueueModes", map[string]any{"steeringMode": val})
			})
		})
		followMode := v.State.FollowUpMode
		if followMode == "" {
			followMode = "one-at-a-time"
		}
		settingsRow(c, p, tr("Follow-up 投递策略"), tr("回合结束后的排队消息是一次逐条还是合并投递"), func() {
			segmented(c, p, tr("Follow-up 策略"), followMode, [][2]string{{"one-at-a-time", "逐条"}, {"all", "全部合并"}}, func(val string) {
				d.changeStateFor(v, "setQueueModes", map[string]any{"followUpMode": val})
			})
		})
	})
}

func (d *desktop) piProviderSettings(c *ui.Context, p palette, s *settingsState) {
	section(c, p, tr("Provider 鉴权（Pi AuthStorage）"), tr("密钥与 OAuth 凭据由 Pi SDK 直接保存在 ~/.pi/agent/auth.json，与 CLI 共享。"), func() {
		groupedBlock(c, p, 0, func() {
			ui.Row(c).FillWidth().Padding(2, 0, 4, 0).Gap(8).Children(func() {
				ui.Row(c).Grow(1).Height(32).Padding(0, 10).Gap(7).Radius(7).Background(p.Active).Children(func() {
					icon(c, "Search", 13, p.Text3)
					ui.TextInput(c, &s.ProviderQuery).Label(tr("搜索 Provider")).Placeholder(tr("搜索 anthropic、openai、google、deepseek…")).Grow(1).Basis(0).MinWidth(0).Height(30).Padding(0).
						Background(ui.Transparent).Border(0, ui.Transparent).FontSize(p.font(fontSmall))
				})
				if button(c, p, tr("刷新"), "RefreshCw", false).Height(32).Disabled(s.Working).Clicked() {
					s.Working = true
					s.Error = ""
					d.reloadPiResources(func(err error) {
						s.Working = false
						if err != nil {
							s.Error = err.Error()
						}
					})
				}
			})
		})

		query := strings.ToLower(strings.TrimSpace(s.ProviderQuery))
		shown := 0
		for _, prov := range d.piConfig.Providers {
			if query != "" {
				hay := strings.ToLower(prov.ID + " " + prov.Name)
				if !strings.Contains(hay, query) {
					continue
				}
			}
			shown++
			prov := prov
			editing := s.EditProvider == prov.ID
			groupedBlock(c.Key("prov-"+prov.ID), p, 8, func() {
				ui.Row(c).FillWidth().Gap(12).AlignItems(ui.Center).Children(func() {
					ui.Column(c).Grow(1).Basis(0).MinWidth(0).Gap(2).Children(func() {
						ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
							ui.Text(c, prov.Name).FontSize(p.font(fontBody)).FontWeight(600).TextColor(p.Text)
							ui.Text(c, prov.ID).Font(monoFont).FontSize(p.font(fontCaption)).TextColor(p.Text3)
							if prov.Configured {
								tag := tr("已配置")
								if prov.IsOAuth {
									tag = "OAuth"
								} else if prov.Source == "environment" {
									tag = "ENV"
								} else if prov.Source == "models_json_key" || prov.Source == "models_json_command" {
									tag = "models.json"
								} else if prov.Source == "stored" {
									tag = "API Key"
								}
								badge(c, p, tag, p.Success, p.SuccessSoft)
							} else {
								badge(c, p, tr("未配置"), p.Text3, p.Subtle)
							}
						})
						sub := trf("%d 个模型", prov.ModelCount)
						if prov.Label != "" {
							sub += " · " + prov.Label
						}
						muted(c, p, sub).FontSize(p.font(fontCaption))
					})

					ui.Row(c).Gap(6).Shrink(0).Children(func() {
						if prov.HasOAuthAuth {
							if button(c, p, tr("OAuth 登录"), "ExternalLink", !prov.Configured).Height(30).Disabled(s.Working).Clicked() {
								s.Working = true
								s.Error = ""
								s.Status = trf("正在启动 %s OAuth 登录…", prov.Name)
								var cfg model.PiConfig
								d.request(d.current(), "loginProviderOAuth", map[string]any{"providerId": prov.ID}, &cfg, func(err error) {
									s.Working = false
									if err != nil {
										s.Status = ""
										s.Error = err.Error()
										return
									}
									d.piConfig = cfg
									s.Status = trf("%s OAuth 登录成功", prov.Name)
									d.refreshConfiguration()
								})
							}
						}
						if prov.HasApiKeyAuth {
							btnLabel := tr("设置 API Key")
							if editing {
								btnLabel = tr("收起")
							}
							if button(c, p, btnLabel, "Pencil", false).Height(30).Disabled(s.Working).Clicked() {
								if editing {
									s.EditProvider = ""
									s.APIKeyDraft = ""
								} else {
									s.EditProvider = prov.ID
									s.APIKeyDraft = ""
								}
							}
						}
						if prov.Configured && (prov.Source == "stored" || prov.IsOAuth) {
							if iconButton(c, p, "Trash2", tr("移除凭据")).Size(30, 30).Disabled(s.Working).Clicked() {
								s.Working = true
								s.Error = ""
								var cfg model.PiConfig
								d.request(d.current(), "logoutProvider", map[string]any{"providerId": prov.ID}, &cfg, func(err error) {
									s.Working = false
									if err != nil {
										s.Error = err.Error()
										return
									}
									d.piConfig = cfg
									s.Status = trf("已移除 %s 的本地凭据", prov.Name)
									d.refreshConfiguration()
								})
							}
						}
					})
				})

				if editing {
					ui.Row(c).FillWidth().Gap(8).Padding(2, 0, 2, 0).Children(func() {
						inp := ui.TextInput(c, &s.APIKeyDraft).Label(tr("API Key")).Placeholder(trf("输入 %s API Key…", prov.Name)).
							Password().Grow(1).Height(34).Radius(7).Border(1, p.Border).Background(p.Input).AutoFocus()
						save := func() {
							key := strings.TrimSpace(s.APIKeyDraft)
							if key == "" {
								s.Error = tr("API Key 不能为空")
								return
							}
							s.Working = true
							s.Error = ""
							var cfg model.PiConfig
							d.request(d.current(), "setProviderApiKey", map[string]any{"providerId": prov.ID, "apiKey": key}, &cfg, func(err error) {
								s.Working = false
								if err != nil {
									s.Error = err.Error()
									return
								}
								d.piConfig = cfg
								s.EditProvider = ""
								s.APIKeyDraft = ""
								s.Status = trf("已保存 %s API Key", prov.Name)
								d.refreshConfiguration()
							})
						}
						if inp.Submitted() {
							save()
						}
						if button(c, p, tr("保存"), "Check", true).Height(34).Disabled(s.Working).Clicked() {
							save()
						}
					})
				}
			})
		}
		if shown == 0 {
			groupedBlock(c, p, 0, func() {
				empty(c, p, tr("没有匹配的 Provider。"))
			})
		}
	})
}

func (d *desktop) piResourcesSettings(c *ui.Context, p palette, s *settingsState) {
	res := d.piConfig.Resources

	section(c, p, tr("Pi 资源目录与重载"), tr("展示当前工作区与 ~/.pi/agent 中已加载的扩展、技能、Prompt 模板与上下文文件（只读）。"), func() {
		settingsRow(c, p, tr("Agent 配置目录"), d.piConfig.AgentDir, func() {
			ui.Row(c).Gap(8).Children(func() {
				if d.piConfig.AgentDir != "" && button(c, p, tr("打开目录"), "FolderOpen", false).Height(30).Clicked() {
					dir := d.piConfig.AgentDir
					go func() { _ = mygo.Shell.OpenPath(dir) }()
				}
				if button(c, p, tr("重新加载"), "RefreshCw", true).Height(30).Disabled(s.Working).Clicked() {
					s.Working = true
					s.Error = ""
					d.reloadPiResources(func(err error) {
						s.Working = false
						if err != nil {
							s.Error = err.Error()
						} else {
							s.Status = tr("已重新加载 Pi 资源")
						}
					})
				}
			})
		})
	})

	section(c, p, trf("扩展 (%d)", len(res.Extensions)), "", func() {
		if len(res.Extensions) == 0 {
			empty(c, p, tr("未发现已加载的 Pi 扩展。"))
		} else {
			for _, ext := range res.Extensions {
				ext := ext
				groupedBlock(c.Key("ext-"+ext.Path), p, 2, func() {
					ui.Row(c).FillWidth().Gap(12).AlignItems(ui.Center).Children(func() {
						ui.Column(c).Grow(1).Basis(0).MinWidth(0).Gap(2).Children(func() {
							ui.Text(c, ext.Name).SingleLine().FontSize(p.font(fontBody)).FontWeight(600).TextColor(p.Text)
							muted(c, p, ext.Path).Font(monoFont).FontSize(p.font(fontMicro)).SingleLine()
						})
						ui.Row(c).Gap(6).Shrink(0).AlignItems(ui.Center).Children(func() {
							badge(c, p, ext.Source, p.Text2, p.Subtle)
							if len(ext.Tools) > 0 {
								badge(c, p, trf("%d 工具", len(ext.Tools)), p.AccentText, p.AccentSoft)
							}
							if len(ext.Commands) > 0 {
								badge(c, p, trf("%d 命令", len(ext.Commands)), p.Text2, p.Active)
							}
						})
					})
				})
			}
		}
	})

	section(c, p, trf("技能 Skills (%d)", len(res.Skills)), tr("在输入框中输入 /skill:<名称> 可直接调用"), func() {
		if len(res.Skills) == 0 {
			empty(c, p, tr("未发现已加载的 Skill。"))
		} else {
			for _, sk := range res.Skills {
				sk := sk
				groupedBlock(c.Key("skill-"+sk.Name+"-"+sk.Path), p, 2, func() {
					ui.Row(c).FillWidth().Gap(12).AlignItems(ui.Center).Children(func() {
						ui.Column(c).Grow(1).Basis(0).MinWidth(0).Gap(2).Children(func() {
							ui.Text(c, "/skill:"+sk.Name).SingleLine().Font(monoFont).FontSize(p.font(fontSmall)).FontWeight(600).TextColor(p.Text)
							if sk.Description != "" {
								muted(c, p, sk.Description).FontSize(p.font(fontCaption)).LineHeight(1.45)
							}
						})
						if sk.Source != "" {
							badge(c, p, sk.Source, p.Text2, p.Subtle)
						}
					})
				})
			}
		}
	})

	section(c, p, trf("Prompt 模板 (%d)", len(res.Prompts)), "", func() {
		if len(res.Prompts) == 0 {
			empty(c, p, tr("未发现 Prompt 模板。"))
		} else {
			for _, tpl := range res.Prompts {
				tpl := tpl
				groupedBlock(c.Key("prompt-"+tpl.Name), p, 2, func() {
					ui.Text(c, "/"+tpl.Name).Font(monoFont).FontSize(p.font(fontSmall)).FontWeight(600).TextColor(p.Text)
					if tpl.Description != "" {
						muted(c, p, tpl.Description).FontSize(p.font(fontCaption)).LineHeight(1.45)
					}
				})
			}
		}
	})

	if len(res.ContextFiles) > 0 {
		section(c, p, trf("上下文文件 (%d)", len(res.ContextFiles)), "", func() {
			for _, f := range res.ContextFiles {
				f := f
				groupedBlock(c.Key("ctx-"+f), p, 0, func() {
					ui.Text(c, f).Font(monoFont).FontSize(p.font(fontCaption)).TextColor(p.Text2).Padding(2, 0)
				})
			}
		})
	}

	if len(res.Diagnostics) > 0 {
		section(c, p, trf("加载诊断 (%d)", len(res.Diagnostics)), "", func() {
			for i, diag := range res.Diagnostics {
				diag := diag
				groupedBlock(c.Key(fmt.Sprintf("diag-%d", i)), p, 2, func() {
					color := p.Warning
					iconName := "TriangleAlert"
					if diag.Type == "error" {
						color = p.Danger
						iconName = "CircleAlert"
					}
					ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Start).Children(func() {
						ui.Box(c).Height(18).Center().Children(func() { icon(c, iconName, 14, color) })
						ui.Column(c).Grow(1).Basis(0).MinWidth(0).Gap(2).Children(func() {
							ui.Text(c, diag.Message).FontSize(p.font(fontCaption)).TextColor(p.Text)
							if diag.Path != "" {
								muted(c, p, diag.Path).Font(monoFont).FontSize(p.font(fontMicro))
							}
						})
					})
				})
			}
		})
	}
}

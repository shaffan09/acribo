package view

import (
	"context"
	"image"
	"log"

	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"
	"github.com/coder/acp-go-sdk"
	"github.com/oligo/gioview/theme"
	"looz.ws/typstify/agent"
	"looz.ws/typstify/i18n"
	"looz.ws/typstify/widgets"
)

// SessionConfigStyle shows a menu for each of the options of the agent, e.g. the model.
type SessionConfigStyle struct {
	Session *agent.ACPSession
	menus   map[acp.SessionConfigId]*configMenu
	// Invalidate is called after an option was changed.
	Invalidate func()
}

type configMenu struct {
	btn  widget.Clickable
	menu widgets.DropMenu
}

const configMenuWidth = unit.Dp(260)

func (s *SessionConfigStyle) Layout(gtx C, th *theme.Theme) D {
	if s.menus == nil {
		s.menus = make(map[acp.SessionConfigId]*configMenu)
	}

	gap := gtx.Dp(unit.Dp(2))
	available := gtx.Constraints.Max.X
	menuWidth := gtx.Dp(configMenuWidth)
	gtx.Constraints.Min = image.Point{}

	var pos, size image.Point
	for _, option := range s.Session.ConfigOptions() {
		id, label, items := s.describe(option)
		if id == "" {
			continue
		}
		state := s.menus[id]
		if state == nil {
			state = &configMenu{}
			s.menus[id] = state
		}
		if state.btn.Clicked(gtx) {
			state.menu.Toggle(gtx)
		}

		macro := op.Record(gtx.Ops)
		dims := configButton(gtx, th, &state.btn, label)
		call := macro.Stop()

		if pos.X > 0 && pos.X+dims.Size.X > available {
			pos = image.Pt(0, size.Y)
		}
		state.menu.Width = configMenuWidth
		state.menu.Above = true
		state.menu.Shift = min(0, available-pos.X-menuWidth)

		stack := op.Offset(pos).Push(gtx.Ops)
		state.menu.Layout(gtx, th, func(gtx C) D {
			call.Add(gtx.Ops)
			return dims
		}, items)
		stack.Pop()

		size = image.Pt(max(size.X, pos.X+dims.Size.X), max(size.Y, pos.Y+dims.Size.Y))
		pos.X += dims.Size.X + gap
	}
	return D{Size: size}
}

func configButton(gtx C, th *theme.Theme, btn *widget.Clickable, text string) D {
	inset := layout.Inset{Top: unit.Dp(4), Bottom: unit.Dp(4), Left: unit.Dp(6), Right: unit.Dp(4)}
	return widgets.Row(gtx, th, btn, false, inset, func(gtx C) D {
		return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
			layout.Rigid(func(gtx C) D {
				gtx.Constraints.Max.X = min(gtx.Constraints.Max.X, gtx.Dp(unit.Dp(150)))
				label := material.Label(th.Theme, th.TextSize*0.9, text)
				label.Color = widgets.MutedColor(th)
				label.MaxLines = 1
				return label.Layout(gtx)
			}),
			layout.Rigid(func(gtx C) D { return chevronDownIcon.Layout(gtx, widgets.FaintColor(th), th.TextSize*0.9) }),
		)
	})
}

// describe returns the text of the button and the menu of an option.
func (s *SessionConfigStyle) describe(option acp.SessionConfigOption) (acp.SessionConfigId, string, []widgets.MenuItem) {
	if b := option.Boolean; b != nil {
		value := i18n.Translate("Off")
		if b.CurrentValue {
			value = i18n.Translate("On")
		}
		return b.Id, b.Name + ": " + value, []widgets.MenuItem{
			{Label: b.Name},
			{Label: i18n.Translate("On"), Checked: b.CurrentValue, OnClick: func() { s.set(b.Id, true) }},
			{Label: i18n.Translate("Off"), Checked: !b.CurrentValue, OnClick: func() { s.set(b.Id, false) }},
		}
	}

	sel := option.Select
	if sel == nil {
		return "", "", nil
	}

	label := string(sel.CurrentValue)
	items := []widgets.MenuItem{{Label: sel.Name}}
	add := func(options []acp.SessionConfigSelectOption) {
		for _, opt := range options {
			if opt.Value == sel.CurrentValue {
				label = opt.Name
			}
			item := widgets.MenuItem{
				Label: opt.Name, Checked: opt.Value == sel.CurrentValue,
				OnClick: func() { s.set(sel.Id, opt.Value) },
			}
			if opt.Description != nil {
				item.Description = *opt.Description
			}
			items = append(items, item)
		}
	}
	if sel.Options.Ungrouped != nil {
		add(*sel.Options.Ungrouped)
	}
	if sel.Options.Grouped != nil {
		for _, group := range *sel.Options.Grouped {
			items = append(items, widgets.MenuItem{Label: group.Name})
			add(group.Options)
		}
	}
	return sel.Id, label, items
}

func (s *SessionConfigStyle) set(id acp.SessionConfigId, value any) {
	go func() {
		if err := s.Session.UpdateConfig(context.Background(), id, value); err != nil {
			log.Println("chat: update option failed: ", err)
		}
		s.Invalidate()
	}()
}

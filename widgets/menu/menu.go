package menu

import (
	"github.com/oligo/gioview/theme"

	"gioui.org/widget"
)

type MenuState struct {
	Options        [][]MenuOption
	OptionStates   []*widget.Clickable
	FocusedOption  int
	RequestDismiss bool
}

type MenuOption struct {
	Layout func(gtx C, th *theme.Theme) D
	// OnClicked is nil if the option is a heading, which can not be selected.
	OnClicked func(gtx C) error
}

// moveFocus moves the focus by step through count items, skipping the headings.
func (m *MenuState) moveFocus(step, count int) {
	for range count {
		m.FocusedOption += step
		if m.FocusedOption >= count {
			m.FocusedOption = 0
		} else if m.FocusedOption < 0 {
			m.FocusedOption = count - 1
		}
		if !m.isHeading(m.FocusedOption) {
			return
		}
	}
	m.FocusedOption = -1
}

func (m *MenuState) isHeading(idx int) bool {
	for _, group := range m.Options {
		if idx < len(group) {
			return group[idx].OnClicked == nil
		}
		idx -= len(group)
	}
	return false
}

func (m *MenuState) SetOptions(options [][]MenuOption) {
	m.FocusedOption = -1
	m.RequestDismiss = false
	m.Options = options
	m.OptionStates = m.OptionStates[:0]

	idx := 0
	for _, group := range options {
		for range group {
			if len(m.OptionStates) < idx+1 {
				m.OptionStates = append(m.OptionStates, &widget.Clickable{})
			}

			idx++
		}
	}
}

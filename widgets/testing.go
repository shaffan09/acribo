package widgets

// LayoutTipForTest lays out a visible tooltip. It is only for the tests in the tests directory.
func LayoutTipForTest(gtx C, style TipIconButtonStyle) D { return layoutTip(gtx, style.Tooltip) }

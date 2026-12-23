package navpanel

import (
	"os"

	appicons "acribo/widgets/icons"
)

var (

	//infoIcon, _       = widget.NewIcon(icons.ActionInfoOutline)
	infoIcon     = appicons.NewSvgIcon(appicons.Info)
	explorerIcon = appicons.NewSvgIcon(appicons.FolderTree)
	viewListIcon = appicons.NewSvgIcon(appicons.List)
	tocIcon      = appicons.NewSvgIcon(appicons.TableOfContents)
	ellipsisIcon = appicons.NewSvgIcon(appicons.Ellipsis)
	functionIcon = appicons.NewSvgIcon(appicons.SquareFunction)
	variableIcon = appicons.NewSvgIcon(appicons.Variable)
	classIcon    = appicons.NewSvgIcon(appicons.Package)
)

func dirExists(path string) bool {
	st, err := os.Stat(path)
	return err == nil && st.IsDir()
}

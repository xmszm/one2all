package main

import (
	_ "embed"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

//go:embed brand/light.svg
var lightLogoData []byte

//go:embed brand/dark.svg
var darkLogoData []byte

var lightLogo = ui.MustParseSVG(lightLogoData)
var darkLogo = ui.MustParseSVG(darkLogoData)

func brandMark() {
	c := ui.Current()
	ui.Image(func() ui.ImageSource {
		if c.Theme().Dark {
			return darkLogo
		}
		return lightLogo
	}).Style(s.Width(36), s.Height(36))
}

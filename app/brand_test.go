package main

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestBrandFollowsTheme(t *testing.T) {
	tt := ui.NewTester(brandMark, 36, 36)
	defer tt.Close()
	tt.SetScale(4)
	for _, dark := range []bool{false, true, false} {
		tt.SetDark(dark)
		tt.Advance(time.Second)
		img := tt.Image()
		// The forehead and the eye should stay high contrast after a theme change.
		gray := func(x, y int) uint8 { return img.RGBAAt(x*img.Bounds().Dx()/100, y*img.Bounds().Dy()/100).R }
		face, eye := gray(50, 30), gray(42, 30)
		if dark && (face < 225 || eye > 30) || !dark && (face > 30 || eye < 225) {
			t.Fatalf("dark=%v: face=%d eye=%d", dark, face, eye)
		}
	}
}

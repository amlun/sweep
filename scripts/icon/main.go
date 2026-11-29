// Command icon generates the app icon from the same vector mark as the UI.
// Regenerate with: go run ./scripts/icon
package main

import (
	"image/png"
	"os"

	"github.com/amlun/sweep/internal/brand"
	native "github.com/egoist/mygo/ui"
)

func main() {
	mark := native.MustParseSVG([]byte(brand.AppIconSVG))
	img := native.Render(func(c *native.Context) {
		theme := native.LightTheme()
		theme.Background = native.Transparent
		c.SetTheme(theme)
		native.Image(c, mark).Size(1024, 1024)
	}, 1024, 1024, 1)
	out := "resources/icon.png"
	if len(os.Args) > 1 {
		out = os.Args[1]
	}
	if err := os.MkdirAll("resources", 0755); err != nil {
		panic(err)
	}
	f, err := os.Create(out)
	if err != nil {
		panic(err)
	}
	if err = png.Encode(f, img); err != nil {
		panic(err)
	}
	if err = f.Close(); err != nil {
		panic(err)
	}
}

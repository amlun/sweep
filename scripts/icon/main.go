// Command icon generates the app icon and the website icon from the shared vector mark.
// Regenerate with: go run ./scripts/icon
package main

import (
	"image/png"
	"os"
	"path/filepath"

	"github.com/amlun/sweep/internal/brand"
	native "github.com/egoist/mygo/ui"
)

func main() {
	appOut := "resources/icon.png"
	webOut := "website/public/sweep-icon.png"
	if len(os.Args) > 1 {
		appOut = os.Args[1]
	}
	if len(os.Args) > 2 {
		webOut = os.Args[2]
	}
	writePNG(appOut, brand.AppIconSVG)
	writePNG(webOut, brand.WebIconSVG)
}

func writePNG(out, svg string) {
	mark := native.MustParseSVG([]byte(svg))
	img := native.Render(func(c *native.Context) {
		theme := native.LightTheme()
		theme.Background = native.Transparent
		c.SetTheme(theme)
		native.Image(c, mark).Size(1024, 1024)
	}, 1024, 1024, 1)
	if err := os.MkdirAll(filepath.Dir(out), 0755); err != nil {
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

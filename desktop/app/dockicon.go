package main

import (
	"runtime"

	"github.com/egoist/mygo"

	"github.com/flexdinesh/stage/desktop/app/icontile"
)

// setDockIcon shows the server's app icon. macOS draws an icon set at run
// time as it is, so the full-bleed square is cut to the macOS tile first.
// Linux gets the server's rounded icon.
func setDockIcon(icon []byte) error {
	if runtime.GOOS == "darwin" {
		shaped, err := icontile.Shape(icon, icontile.Margin)
		if err != nil {
			return err
		}
		icon = shaped
	}
	return mygo.App.Dock.SetIcon(icon)
}

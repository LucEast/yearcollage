package main

import (
	"os"

	"fyne.io/fyne/v2"
	fyneapp "fyne.io/fyne/v2/app"
)

// main opens the window; an optional argument preselects the photo folder.
func main() {
	a := fyneapp.NewWithID("io.github.luceast.yearcollage")
	w := a.NewWindow("YearCollage")
	u := newUI(w)
	w.Resize(fyne.NewSize(1100, 720))
	if len(os.Args) > 1 {
		u.openFolder(os.Args[1])
	}
	w.ShowAndRun()
}

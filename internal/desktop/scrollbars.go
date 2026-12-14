package desktop

import (
	"time"

	"github.com/egoist/mygo/ui"
)

const scrollbarHideDelay = 1200 * time.Millisecond

func autoHideScrollbars(el ui.Element) ui.Element {
	c := ui.Current()
	hovered := false
	var cancelHide func()
	cancelPending := func() {
		if cancelHide != nil {
			cancelHide()
			cancelHide = nil
		}
	}
	ui.OnCleanup(cancelPending)
	el.OnHover(func(in bool) {
		hovered = in
		cancelPending()
		if in {
			el.KeepScrollbars(true)
			return
		}
		cancelHide = c.After(scrollbarHideDelay, func() {
			cancelHide = nil
			if !hovered && el.Valid() {
				el.KeepScrollbars(false)
			}
		})
	})
	return el
}

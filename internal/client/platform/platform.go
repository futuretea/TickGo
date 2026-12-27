package platform

import (
	"github.com/egoist/mygo"
	"github.com/futuretea/tickgo/internal/client/pomodoro"
)

// Shell abstracts desktop- vs mobile-specific native integrations (tray, global hotkey,
// floating quick-add panel, notifications, background task keep-alive, and haptics).
type Shell interface {
	Setup(mainWin *mygo.Window, eng *pomodoro.Engine)
	SetTrayTitle(title string)
	ToggleQuickAdd()
	HideQuickAdd()
	Notify(id, title, body string)
	HapticSuccess()
	HapticSelection()
	RunBackgroundTask(reason string, fn func())
	Close()
}

// NoopShell is used in headless tests where no OS windowing system is active.
type NoopShell struct{}

func (NoopShell) Setup(*mygo.Window, *pomodoro.Engine) {}
func (NoopShell) SetTrayTitle(string)                  {}
func (NoopShell) ToggleQuickAdd()                      {}
func (NoopShell) HideQuickAdd()                        {}
func (NoopShell) Notify(string, string, string)        {}
func (NoopShell) HapticSuccess()                       {}
func (NoopShell) HapticSelection()                     {}
func (NoopShell) RunBackgroundTask(_ string, fn func()) {
	if fn != nil {
		fn()
	}
}
func (NoopShell) Close() {}

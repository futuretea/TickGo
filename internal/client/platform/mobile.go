//go:build ios || android

package platform

import (
	"github.com/egoist/mygo"
	"github.com/futuretea/tickgo/internal/client/pomodoro"
)

// MobileShell implements native notifications, haptics, system bar styling, and background sync keep-alive for iOS/Android.
type MobileShell struct{}

// NewShell returns the platform Shell for mobile targets.
func NewShell() Shell {
	return &MobileShell{}
}

// Setup configures automatic system status/navigation bar contrast on phones and tablets.
func (m *MobileShell) Setup(*mygo.Window, *pomodoro.Engine) {
	mygo.SystemBars.SetStyle(mygo.BarStyleAuto)
}

func (m *MobileShell) SetTrayTitle(string) {}
func (m *MobileShell) ToggleQuickAdd()     {}
func (m *MobileShell) HideQuickAdd()       {}

// Notify posts a local notification on iOS/Android.
func (m *MobileShell) Notify(id, title, body string) {
	if !mygo.NotificationsSupported() {
		return
	}
	n := mygo.NewNotification(mygo.NotificationOptions{
		ID:    id,
		Title: title,
		Body:  body,
	})
	_ = n.Show()
}

// HapticSuccess plays a confirmation haptic pulse on mobile devices.
func (m *MobileShell) HapticSuccess() {
	mygo.Haptics.Success()
}

// HapticSelection plays a light selection tick on mobile devices.
func (m *MobileShell) HapticSelection() {
	mygo.Haptics.Selection()
}

// RunBackgroundTask requests an OS background execution window (iOS background task / Android foreground service)
// so an in-flight sync flush finishes cleanly when the user leaves the app.
func (m *MobileShell) RunBackgroundTask(reason string, fn func()) {
	if fn == nil {
		return
	}
	go func() {
		release := mygo.Power.KeepRunning(reason)
		defer release()
		fn()
	}()
}

func (m *MobileShell) Close() {}

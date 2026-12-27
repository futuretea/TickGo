//go:build ios || android

package platform

import (
	"github.com/egoist/mygo"
	"github.com/futuretea/tickgo/internal/client/pomodoro"
)

// MobileShell implements native notifications and haptic feedback for iOS and Android.
type MobileShell struct{}

// NewShell returns the platform Shell for mobile targets.
func NewShell() Shell {
	return &MobileShell{}
}

func (m *MobileShell) Setup(*mygo.Window, *pomodoro.Engine) {}
func (m *MobileShell) SetTrayTitle(string)                  {}
func (m *MobileShell) ToggleQuickAdd()                      {}
func (m *MobileShell) HideQuickAdd()                        {}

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

func (m *MobileShell) Close() {}

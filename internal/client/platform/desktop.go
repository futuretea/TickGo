//go:build !ios && !android

package platform

import (
	_ "embed"
	"log"
	"sync"

	"github.com/egoist/mygo"
	"github.com/futuretea/tickgo/internal/client/pomodoro"
)

//go:embed tray_icon.png
var trayIconPNG []byte

const quickAddShortcut = "CmdOrCtrl+Shift+Space"

// DesktopShell wires macOS/Windows/Linux tray, floating quick-add panel, global shortcut, and notifications.
type DesktopShell struct {
	mu       sync.Mutex
	mainWin  *mygo.Window
	quickWin *mygo.Window
	tray     *mygo.Tray
	engine   *pomodoro.Engine
}

// NewShell returns the platform Shell for desktop targets.
func NewShell() Shell {
	return &DesktopShell{}
}

// Setup creates the desktop tray icon, floating quick-add panel, hide-to-tray behavior, and global shortcut.
func (d *DesktopShell) Setup(mainWin *mygo.Window, eng *pomodoro.Engine) {
	d.mu.Lock()
	d.mainWin = mainWin
	d.engine = eng
	d.mu.Unlock()

	d.setupQuickAddPanel()
	d.setupTray()
	d.setupHideToTray(mainWin)

	if err := mygo.GlobalShortcut.Register(quickAddShortcut, func() {
		d.ToggleQuickAdd()
	}); err != nil {
		log.Printf("global shortcut %s unavailable: %v", quickAddShortcut, err)
	}
}

func (d *DesktopShell) setupQuickAddPanel() {
	panel := mygo.NewWindow(mygo.WindowOptions{
		Title:           "TickGo Quick Add",
		Panel:           true,
		Hidden:          true,
		Frameless:       true,
		CornerRadius:    14,
		Width:           560,
		Height:          156,
		DisableResize:   true,
		BackgroundColor: "light-dark(#ffffff, #0f172a)",
		URL:             "/#quickadd",
	})
	panel.OnClose(func(e *mygo.CloseEvent) {
		if !e.Quitting {
			e.PreventDefault()
			panel.Hide()
		}
	})
	panel.OnBlur(func() {
		panel.Hide()
	})
	d.mu.Lock()
	d.quickWin = panel
	d.mu.Unlock()
}

func (d *DesktopShell) setupTray() {
	tray, err := mygo.NewTray(mygo.TrayOptions{
		ID:              "tickgo.status",
		Icon:            trayIconPNG,
		IconIsTemplate:  true,
		MonospacedTitle: true,
		ToolTip:         "TickGo",
	})
	if err != nil {
		log.Printf("tray setup skipped: %v", err)
		return
	}
	tray.SetAccessibilityLabel("TickGo")
	tray.SetMenu(d.buildTrayMenu())
	tray.OnMenuWillOpen(func() {
		tray.SetMenu(d.buildTrayMenu())
	})

	d.mu.Lock()
	d.tray = tray
	d.mu.Unlock()
}

func (d *DesktopShell) setupHideToTray(mainWin *mygo.Window) {
	if mainWin == nil {
		return
	}
	mainWin.OnClose(func(e *mygo.CloseEvent) {
		d.mu.Lock()
		hasTray := d.tray != nil
		d.mu.Unlock()
		if !e.Quitting && hasTray {
			e.PreventDefault()
			mainWin.Hide()
		}
	})
	mygo.App.OnActivate(func(hasVisibleWindows bool) {
		if !hasVisibleWindows {
			d.showMainWindow()
		}
	})
}

func (d *DesktopShell) buildTrayMenu() *mygo.Menu {
	d.mu.Lock()
	eng := d.engine
	d.mu.Unlock()

	var items []*mygo.MenuItem
	if eng != nil {
		snap := eng.Snapshot()
		switch snap.State {
		case pomodoro.StateRunning:
			label := "专注中 " + snap.TrayText
			if snap.Phase != pomodoro.PhaseFocus {
				label = "休息中 " + snap.TrayText
			}
			items = append(items,
				&mygo.MenuItem{ID: "pomo.status", Label: label, Disabled: true},
				&mygo.MenuItem{ID: "pomo.pause", Label: "暂停计时", Click: func(*mygo.MenuItem, *mygo.Window) { eng.Pause() }},
				&mygo.MenuItem{ID: "pomo.stop", Label: "结束计时", Click: func(*mygo.MenuItem, *mygo.Window) { eng.Stop() }},
			)
		case pomodoro.StatePaused:
			items = append(items,
				&mygo.MenuItem{ID: "pomo.status", Label: "已暂停 " + snap.TrayText, Disabled: true},
				&mygo.MenuItem{ID: "pomo.resume", Label: "继续计时", Click: func(*mygo.MenuItem, *mygo.Window) { eng.Resume() }},
				&mygo.MenuItem{ID: "pomo.stop", Label: "结束计时", Click: func(*mygo.MenuItem, *mygo.Window) { eng.Stop() }},
			)
		default:
			items = append(items,
				&mygo.MenuItem{ID: "pomo.start", Label: "开始 25 分钟番茄专注", Click: func(*mygo.MenuItem, *mygo.Window) { eng.StartFocus("", "", 25) }},
			)
		}
		items = append(items, mygo.Separator())
	}

	items = append(items,
		&mygo.MenuItem{
			ID:          "app.quickadd",
			Label:       "快速添加任务",
			Accelerator: quickAddShortcut,
			Click:       func(*mygo.MenuItem, *mygo.Window) { d.ToggleQuickAdd() },
		},
		&mygo.MenuItem{
			ID:    "app.show",
			Label: "打开 TickGo",
			Click: func(*mygo.MenuItem, *mygo.Window) { d.showMainWindow() },
		},
		mygo.Separator(),
		&mygo.MenuItem{
			ID:    "app.quit",
			Label: "退出 TickGo",
			Click: func(*mygo.MenuItem, *mygo.Window) { mygo.App.Quit() },
		},
	)
	return mygo.NewMenu(items)
}

func (d *DesktopShell) showMainWindow() {
	d.mu.Lock()
	win := d.mainWin
	d.mu.Unlock()
	if win != nil {
		win.Show()
		win.Restore()
		win.Focus()
	}
}

// SetTrayTitle updates the monospaced menu bar title beside the tray icon.
func (d *DesktopShell) SetTrayTitle(title string) {
	d.mu.Lock()
	tray := d.tray
	d.mu.Unlock()
	if tray != nil {
		tray.SetTitle(title)
	}
}

// ToggleQuickAdd shows or hides the floating quick-add panel.
func (d *DesktopShell) ToggleQuickAdd() {
	d.mu.Lock()
	panel := d.quickWin
	d.mu.Unlock()
	if panel == nil {
		return
	}
	if panel.IsVisible() {
		panel.Hide()
		return
	}
	panel.Center()
	panel.Show()
	panel.Focus()
}

// HideQuickAdd hides the floating quick-add panel if open.
func (d *DesktopShell) HideQuickAdd() {
	d.mu.Lock()
	panel := d.quickWin
	d.mu.Unlock()
	if panel != nil {
		panel.Hide()
	}
}

// Notify displays a native desktop notification.
func (d *DesktopShell) Notify(id, title, body string) {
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

func (d *DesktopShell) HapticSuccess()   {}
func (d *DesktopShell) HapticSelection() {}

// RunBackgroundTask acquires a short power assertion synchronously while active,
// then executes fn asynchronously and releases the assertion when done.
func (d *DesktopShell) RunBackgroundTask(reason string, fn func()) {
	if fn == nil {
		return
	}
	release := mygo.Power.KeepRunning(reason)
	go func() {
		defer release()
		fn()
	}()
}

// Close unregisters global shortcuts and tears down the tray icon.
func (d *DesktopShell) Close() {
	mygo.GlobalShortcut.UnregisterAll()
	d.mu.Lock()
	tray := d.tray
	d.tray = nil
	d.mu.Unlock()
	if tray != nil {
		tray.Destroy()
	}
}

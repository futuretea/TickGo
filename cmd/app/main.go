package main

import (
	"context"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/futuretea/tickgo/internal/client/ai"
	"github.com/futuretea/tickgo/internal/client/platform"
	"github.com/futuretea/tickgo/internal/client/pomodoro"
	"github.com/futuretea/tickgo/internal/client/reminder"
	"github.com/futuretea/tickgo/internal/client/secrets"
	"github.com/futuretea/tickgo/internal/client/service"
	"github.com/futuretea/tickgo/internal/client/store"
	"github.com/futuretea/tickgo/internal/client/syncer"
	"github.com/futuretea/tickgo/internal/domain"
)

const defaultAppVersion = "0.1.0"

func resolveAppVersion(packaged, fallback string) string {
	if v := strings.TrimSpace(packaged); v != "" {
		return v
	}
	return fallback
}

func main() {
	dataDirOverride := os.Getenv("TICKGO_DATA_DIR")
	// Skip single-instance lock during `mygo generate` / `mygo dev` binding extraction.
	if os.Getenv("MYGO_GENERATE") == "" && dataDirOverride == "" && !mygo.App.RequestSingleInstanceLock() {
		return
	}

	// Bind services before App.Run() without touching SQLite/FFI yet so binding generation stays side-effect free.
	services := service.NewBundle(defaultAppVersion)
	bindServices(services)

	var mainWin *mygo.Window
	mygo.App.OnSecondInstance(func([]string, string) {
		if mainWin != nil {
			mainWin.Show()
			mainWin.Restore()
			mainWin.Focus()
		}
	})

	mygo.App.WhenReady(func() {
		mainWin = startRuntime(services, dataDirOverride)
	})

	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}

func bindServices(services *service.Bundle) {
	mygo.Bind(services.App)
	mygo.Bind(services.Tasks)
	mygo.Bind(services.Lists)
	mygo.Bind(services.Tags)
	mygo.Bind(services.Pomodoro)
	mygo.Bind(services.Sync)
	mygo.Bind(services.AI)
}

func startRuntime(services *service.Bundle, dataDirOverride string) *mygo.Window {
	dbPath, err := resolveDBPath(dataDirOverride)
	if err != nil {
		log.Fatalf("resolve database path: %v", err)
	}

	appCtx, cancelApp := context.WithCancel(context.Background())
	localStore, err := store.Open(appCtx, dbPath)
	if err != nil {
		cancelApp()
		log.Fatalf("open local store: %v", err)
	}

	credSecrets := newSecretStore(
		mygo.IsDev(),
		os.Getenv("TICKGO_MEMORY_SECRETS"),
		dataDirOverride,
		localStore.DeviceID(),
	)
	syncEngine := newSyncEngine(appCtx, localStore, credSecrets)
	aiEngine := ai.NewEngine(localStore, credSecrets, nil)
	shell := platform.NewShell()
	pomoEngine := pomodoro.NewEngine(
		pomodoro.DefaultConfig(),
		nil,
		newPomodoroCallbacks(appCtx, localStore, syncEngine, shell),
	)
	remSched := reminder.NewScheduler(localStore, shell.Notify, 15*time.Second, nil)
	extWatcher := newExternalChangeWatcher(
		localStore.DataVersion,
		func() {
			_ = service.DataChanged.Broadcast(service.DataChangedEvent{
				Scope: "external",
				AtMs:  time.Now().UnixMilli(),
			})
			syncEngine.NotifyLocalChange()
		},
		1500*time.Millisecond,
	)

	service.SetAppVersion(services, resolveAppVersion(mygo.App.Version(), defaultAppVersion))
	service.Attach(services, localStore, shell, pomoEngine, syncEngine, aiEngine)
	registerLifecycleHooks(appCtx, cancelApp, localStore, syncEngine, remSched, pomoEngine, shell, extWatcher)

	mainWin := mygo.NewWindow(mygo.WindowOptions{
		Title:           "TickGo",
		Width:           1200,
		Height:          780,
		MinWidth:        360,
		MinHeight:       540,
		BackgroundColor: "light-dark(#f8fafc, #020617)",
		StateKey:        "main",
		URL:             "/",
	})
	shell.Setup(mainWin, pomoEngine)
	go pomoEngine.RunTicker()
	go remSched.Run(appCtx)
	go syncEngine.Run(appCtx)
	go extWatcher.Run(appCtx)
	return mainWin
}

func newSyncEngine(appCtx context.Context, localStore *store.Store, sec syncer.SecretStore) *syncer.Engine {
	return syncer.New(appCtx, localStore, sec, syncer.Callbacks{
		OnStatusChange: func(st syncer.Status) {
			_ = service.SyncStatusChanged.Broadcast(st)
		},
		OnDataApplied: func(_ int) {
			_ = service.DataChanged.Broadcast(service.DataChangedEvent{
				Scope: "sync",
				AtMs:  time.Now().UnixMilli(),
			})
		},
	})
}

func newPomodoroCallbacks(
	appCtx context.Context,
	localStore *store.Store,
	syncEngine *syncer.Engine,
	shell platform.Shell,
) pomodoro.Callbacks {
	return pomodoro.Callbacks{
		OnChange: func(snap pomodoro.Snapshot) {
			shell.SetTrayTitle(snap.TrayText)
			_ = service.PomodoroTick.Broadcast(snap)
		},
		OnRecord: func(session domain.FocusSession) {
			saveCtx, cancel := context.WithTimeout(appCtx, 5*time.Second)
			defer cancel()
			if _, err := localStore.SaveFocusSession(saveCtx, session); err != nil {
				log.Printf("save focus session: %v", err)
				return
			}
			syncEngine.NotifyLocalChange()
			_ = service.DataChanged.Broadcast(service.DataChangedEvent{
				Scope: "focus",
				AtMs:  time.Now().UnixMilli(),
			})
		},
		OnComplete: func(phase pomodoro.Phase, taskTitle string) {
			shell.HapticSuccess()
			if phase == pomodoro.PhaseFocus {
				body := "本轮番茄专注已完成，休息一下吧。"
				if taskTitle != "" {
					body = "已完成「" + taskTitle + "」本轮专注，休息一下吧。"
				}
				shell.Notify("pomodoro-complete", "番茄钟完成", body)
			} else {
				shell.Notify("pomodoro-break-complete", "休息结束", "准备好开始下一轮专注了吗？")
			}
		},
	}
}

func registerLifecycleHooks(
	appCtx context.Context,
	cancelApp context.CancelFunc,
	localStore *store.Store,
	syncEngine *syncer.Engine,
	remSched *reminder.Scheduler,
	pomoEngine *pomodoro.Engine,
	shell platform.Shell,
	extWatcher *externalChangeWatcher,
) {
	offNet := mygo.Network.OnChanged(func(st mygo.NetworkStatus) {
		if st.Online {
			syncEngine.WakeReconnect()
		}
	})
	offActive := mygo.App.OnDidBecomeActive(func() {
		syncEngine.ProbeOrReconnect()
		extWatcher.Wake()
	})
	offResign := mygo.App.OnDidResignActive(func() {
		// Skip OS background keep-alive when operating in local-only offline mode.
		if !syncEngine.Status(appCtx).LoggedIn {
			return
		}
		shell.RunBackgroundTask("正在后台同步待办数据", func() {
			flushCtx, cancel := context.WithTimeout(appCtx, 5*time.Second)
			defer cancel()
			_ = syncEngine.SyncNow(flushCtx)
		})
	})
	offResume := mygo.Power.OnResume(func() {
		syncEngine.WakeReconnect()
	})

	mygo.App.OnQuit(func() {
		offNet()
		offActive()
		offResign()
		offResume()
		cancelApp()
		syncEngine.Close()
		remSched.Close()
		pomoEngine.Close()
		shell.Close()
		_ = localStore.Close()
	})
}

func newSecretStore(isDev bool, memSecretsEnv, dataDirOverride, deviceID string) secrets.SecretStore {
	switch strings.TrimSpace(memSecretsEnv) {
	case "1":
		return secrets.NewMemorySecrets()
	case "0":
		// Explicitly opt into OS Keychain even during local development.
	default:
		if isDev {
			return secrets.NewMemorySecrets()
		}
	}
	secretPrefix := ""
	if dataDirOverride != "" {
		secretPrefix = deviceID
	}
	return secrets.NewKeychainSecrets(secretPrefix)
}

func resolveDBPath(overrideDir string) (string, error) {
	dir := overrideDir
	if dir == "" {
		var err error
		dir, err = mygo.App.Path(mygo.PathUserData)
		if err != nil {
			return "", err
		}
	}
	return filepath.Join(dir, "tickgo.db"), nil
}

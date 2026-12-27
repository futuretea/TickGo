package main

import (
	"context"
	"log"
	"os"
	"path/filepath"

	"github.com/egoist/mygo"
	"github.com/futuretea/tickgo/internal/client/service"
	"github.com/futuretea/tickgo/internal/client/store"
)

const appVersion = "0.1.0"

func main() {
	dataDirOverride := os.Getenv("TICKGO_DATA_DIR")
	if dataDirOverride == "" && !mygo.App.RequestSingleInstanceLock() {
		return
	}

	dbPath, err := resolveDBPath(dataDirOverride)
	if err != nil {
		log.Fatalf("resolve database path: %v", err)
	}

	localStore, err := store.Open(context.Background(), dbPath)
	if err != nil {
		log.Fatalf("open local store: %v", err)
	}
	mygo.App.OnQuit(func() {
		_ = localStore.Close()
	})

	mygo.Bind(service.NewAppService(localStore, appVersion))
	mygo.Bind(service.NewTaskService(localStore))
	mygo.Bind(service.NewListService(localStore))
	mygo.Bind(service.NewTagService(localStore))

	var mainWin *mygo.Window
	mygo.App.OnSecondInstance(func([]string, string) {
		if mainWin != nil {
			mainWin.Restore()
			mainWin.Focus()
		}
	})

	mygo.App.WhenReady(func() {
		mainWin = mygo.NewWindow(mygo.WindowOptions{
			Title:           "TickGo",
			Width:           1180,
			Height:          760,
			MinWidth:        360,
			MinHeight:       540,
			BackgroundColor: "light-dark(#f8fafc, #020617)",
			StateKey:        "main",
			URL:             "/",
		})
	})

	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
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

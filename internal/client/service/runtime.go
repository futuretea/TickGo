package service

import (
	"strings"

	"github.com/futuretea/tickgo/internal/client/ai"
	"github.com/futuretea/tickgo/internal/client/platform"
	"github.com/futuretea/tickgo/internal/client/pomodoro"
	"github.com/futuretea/tickgo/internal/client/store"
	"github.com/futuretea/tickgo/internal/client/syncer"
)

// Bundle holds all bound MyGo service instances so main() can bind them before App.Run()
// without opening SQLite/FFI during `mygo generate` / `mygo dev` binding extraction.
type Bundle struct {
	App      *AppService
	Tasks    *TaskService
	Lists    *ListService
	Tags     *TagService
	Pomodoro *PomodoroService
	Sync     *SyncService
	AI       *AIService
}

// NewBundle creates unbound service shells safe to pass to mygo.Bind before App.Run().
func NewBundle(version string) *Bundle {
	return &Bundle{
		App:      NewAppService(nil, version),
		Tasks:    NewTaskService(nil, nil, nil),
		Lists:    NewListService(nil, nil),
		Tags:     NewTagService(nil, nil),
		Pomodoro: NewPomodoroService(nil, nil),
		Sync:     NewSyncService(nil),
		AI:       NewAIService(nil, nil),
	}
}

// SetAppVersion updates the bound AppService version inside WhenReady without exposing an IPC method.
func SetAppVersion(b *Bundle, version string) {
	if b == nil || b.App == nil {
		return
	}
	if trimmed := strings.TrimSpace(version); trimmed != "" {
		b.App.version = trimmed
	}
}

// Attach wires live runtime dependencies into a Bundle inside mygo.App.WhenReady before opening windows.
func Attach(b *Bundle, st *store.Store, sh platform.Shell, pomo *pomodoro.Engine, syncEng *syncer.Engine, aiEng *ai.Engine) {
	if sh == nil {
		sh = platform.NoopShell{}
	}
	var onMutate MutationNotifier
	if syncEng != nil {
		onMutate = syncEng.NotifyLocalChange
	}
	b.App.store = st
	b.App.onMutate = onMutate
	b.Tasks.store = st
	b.Tasks.shell = sh
	b.Tasks.onMutate = onMutate
	b.Lists.store = st
	b.Lists.onMutate = onMutate
	b.Tags.store = st
	b.Tags.onMutate = onMutate
	b.Pomodoro.store = st
	b.Pomodoro.engine = pomo
	b.Sync.engine = syncEng
	b.AI.engine = aiEng
	b.AI.onMutate = onMutate
}

package store

// CurrentSchemaVersion is the latest client SQLite schema version applied by Open.
const CurrentSchemaVersion int64 = 4

type migration struct {
	version    int64
	statements []string
}

var migrations = []migration{
	{
		version: 1,
		statements: []string{
			`CREATE TABLE lists (
				id TEXT PRIMARY KEY,
				name TEXT NOT NULL,
				color TEXT NOT NULL DEFAULT '',
				icon TEXT NOT NULL DEFAULT '',
				sort_order INTEGER NOT NULL DEFAULT 0,
				archived INTEGER NOT NULL DEFAULT 0,
				updated_at_ms INTEGER NOT NULL,
				updated_by_device TEXT NOT NULL,
				deleted_at_ms INTEGER,
				server_seq INTEGER NOT NULL DEFAULT 0
			)`,
			`CREATE TABLE tasks (
				id TEXT PRIMARY KEY,
				list_id TEXT REFERENCES lists(id) ON DELETE SET NULL,
				title TEXT NOT NULL,
				notes TEXT NOT NULL DEFAULT '',
				status TEXT NOT NULL DEFAULT 'todo',
				priority INTEGER NOT NULL DEFAULT 0,
				due_at_ms INTEGER,
				due_all_day INTEGER NOT NULL DEFAULT 0,
				due_tz TEXT NOT NULL DEFAULT '',
				remind_at_ms INTEGER,
				recurrence_rule TEXT NOT NULL DEFAULT '',
				completed_at_ms INTEGER,
				sort_order INTEGER NOT NULL DEFAULT 0,
				created_at_ms INTEGER NOT NULL,
				updated_at_ms INTEGER NOT NULL,
				updated_by_device TEXT NOT NULL,
				deleted_at_ms INTEGER,
				server_seq INTEGER NOT NULL DEFAULT 0
			)`,
			`CREATE INDEX idx_tasks_list_status ON tasks(list_id, status) WHERE deleted_at_ms IS NULL`,
			`CREATE INDEX idx_tasks_due ON tasks(due_at_ms) WHERE deleted_at_ms IS NULL`,
			`CREATE TABLE subtasks (
				id TEXT PRIMARY KEY,
				task_id TEXT NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
				title TEXT NOT NULL,
				done INTEGER NOT NULL DEFAULT 0,
				sort_order INTEGER NOT NULL DEFAULT 0,
				updated_at_ms INTEGER NOT NULL,
				updated_by_device TEXT NOT NULL,
				deleted_at_ms INTEGER,
				server_seq INTEGER NOT NULL DEFAULT 0
			)`,
			`CREATE INDEX idx_subtasks_task_id ON subtasks(task_id) WHERE deleted_at_ms IS NULL`,
			`CREATE TABLE tags (
				id TEXT PRIMARY KEY,
				name TEXT NOT NULL,
				normalized_name TEXT NOT NULL,
				color TEXT NOT NULL DEFAULT '',
				updated_at_ms INTEGER NOT NULL,
				updated_by_device TEXT NOT NULL,
				deleted_at_ms INTEGER,
				server_seq INTEGER NOT NULL DEFAULT 0
			)`,
			`CREATE UNIQUE INDEX idx_tags_norm_name ON tags(normalized_name) WHERE deleted_at_ms IS NULL`,
			`CREATE TABLE task_tags (
				task_id TEXT NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
				tag_id TEXT NOT NULL REFERENCES tags(id) ON DELETE CASCADE,
				updated_at_ms INTEGER NOT NULL,
				updated_by_device TEXT NOT NULL,
				deleted_at_ms INTEGER,
				server_seq INTEGER NOT NULL DEFAULT 0,
				PRIMARY KEY (task_id, tag_id)
			)`,
			`CREATE TABLE focus_sessions (
				id TEXT PRIMARY KEY,
				task_id TEXT REFERENCES tasks(id) ON DELETE SET NULL,
				mode TEXT NOT NULL,
				planned_sec INTEGER NOT NULL,
				actual_sec INTEGER NOT NULL,
				started_at_ms INTEGER NOT NULL,
				ended_at_ms INTEGER NOT NULL,
				status TEXT NOT NULL,
				note TEXT NOT NULL DEFAULT '',
				updated_at_ms INTEGER NOT NULL,
				updated_by_device TEXT NOT NULL,
				deleted_at_ms INTEGER,
				server_seq INTEGER NOT NULL DEFAULT 0
			)`,
			`CREATE INDEX idx_focus_sessions_started ON focus_sessions(started_at_ms) WHERE deleted_at_ms IS NULL`,
			`CREATE TABLE sync_outbox (
				entity_type TEXT NOT NULL,
				entity_id TEXT NOT NULL,
				updated_at_ms INTEGER NOT NULL,
				updated_by_device TEXT NOT NULL,
				deleted_at_ms INTEGER,
				payload_json TEXT,
				created_at_ms INTEGER NOT NULL,
				PRIMARY KEY (entity_type, entity_id)
			)`,
			`CREATE TABLE sync_meta (
				key TEXT PRIMARY KEY,
				value TEXT NOT NULL
			)`,
			`CREATE VIRTUAL TABLE tasks_fts USING fts5(
				task_id UNINDEXED,
				title,
				notes
			)`,
		},
	},
	{
		version: 2,
		statements: []string{
			`CREATE TABLE local_fired_reminders (
				task_id TEXT PRIMARY KEY,
				remind_at_ms INTEGER NOT NULL,
				fired_at_ms INTEGER NOT NULL
			)`,
		},
	},
	{
		version: 3,
		statements: []string{
			`CREATE TABLE ai_action_batches (
				id TEXT PRIMARY KEY,
				source TEXT NOT NULL,
				summary TEXT NOT NULL,
				op_count INTEGER NOT NULL DEFAULT 0,
				ops_json TEXT NOT NULL,
				undo_json TEXT NOT NULL,
				created_at_ms INTEGER NOT NULL,
				undone_at_ms INTEGER
			)`,
			`CREATE INDEX idx_ai_action_batches_created ON ai_action_batches(created_at_ms DESC)`,
		},
	},
	{
		version: 4,
		statements: []string{
			`ALTER TABLE tasks ADD COLUMN start_at_ms INTEGER`,
			`ALTER TABLE tasks ADD COLUMN duration_min INTEGER NOT NULL DEFAULT 0`,
			`CREATE INDEX idx_tasks_start ON tasks(start_at_ms) WHERE deleted_at_ms IS NULL AND start_at_ms IS NOT NULL`,
		},
	},
}

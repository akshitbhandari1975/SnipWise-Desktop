package store

// FTS mirrors the snips table through triggers, so a capture insert and its
// search index update are one SQLite transaction even if callers forget FTS.
var schemaV1 = []string{
	`CREATE TABLE folders (
		id TEXT PRIMARY KEY,
		name TEXT NOT NULL,
		parent_id TEXT REFERENCES folders(id),
		color TEXT NOT NULL DEFAULT '',
		icon TEXT NOT NULL DEFAULT '',
		sort_order INTEGER NOT NULL DEFAULT 0,
		deleted INTEGER NOT NULL DEFAULT 0 CHECK (deleted IN (0,1)),
		created_at_ms INTEGER NOT NULL,
		updated_at_ms INTEGER NOT NULL
	)`,
	`CREATE UNIQUE INDEX folders_name_live ON folders(name COLLATE NOCASE, IFNULL(parent_id, '')) WHERE deleted=0`,
	`CREATE TABLE snips (
		id TEXT PRIMARY KEY,
		type INTEGER NOT NULL CHECK (type BETWEEN 1 AND 5),
		title TEXT NOT NULL,
		content TEXT NOT NULL,
		folder_id TEXT REFERENCES folders(id),
		content_hash TEXT NOT NULL,
		blob_ref TEXT NOT NULL DEFAULT '',
		pinned INTEGER NOT NULL DEFAULT 0 CHECK (pinned IN (0,1)),
		favorite INTEGER NOT NULL DEFAULT 0 CHECK (favorite IN (0,1)),
		deleted INTEGER NOT NULL DEFAULT 0 CHECK (deleted IN (0,1)),
		created_at_ms INTEGER NOT NULL,
		updated_at_ms INTEGER NOT NULL
	)`,
	`CREATE INDEX snips_recent ON snips(deleted, created_at_ms DESC)`,
	`CREATE INDEX snips_folder_recent ON snips(folder_id, deleted, created_at_ms DESC)`,
	`CREATE INDEX snips_type_recent ON snips(type, deleted, created_at_ms DESC)`,
	`CREATE VIRTUAL TABLE snips_fts USING fts5(title, content, content='snips', content_rowid='rowid', tokenize='unicode61')`,
	`CREATE TRIGGER snips_fts_insert AFTER INSERT ON snips BEGIN
		INSERT INTO snips_fts(rowid, title, content) VALUES (new.rowid, new.title, new.content);
	END`,
	`CREATE TRIGGER snips_fts_delete AFTER DELETE ON snips BEGIN
		INSERT INTO snips_fts(snips_fts, rowid, title, content) VALUES ('delete', old.rowid, old.title, old.content);
	END`,
	`CREATE TRIGGER snips_fts_update AFTER UPDATE OF title, content ON snips BEGIN
		INSERT INTO snips_fts(snips_fts, rowid, title, content) VALUES ('delete', old.rowid, old.title, old.content);
		INSERT INTO snips_fts(rowid, title, content) VALUES (new.rowid, new.title, new.content);
	END`,
}

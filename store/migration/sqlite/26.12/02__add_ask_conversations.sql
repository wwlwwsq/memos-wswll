CREATE TABLE IF NOT EXISTS ask_project (
  id         INTEGER PRIMARY KEY AUTOINCREMENT,
  uid        TEXT    NOT NULL UNIQUE,
  creator_id INTEGER NOT NULL,
  title      TEXT    NOT NULL DEFAULT '',
  memory     TEXT    NOT NULL DEFAULT '',
  created_ts BIGINT  NOT NULL DEFAULT (strftime('%s', 'now')),
  updated_ts BIGINT  NOT NULL DEFAULT (strftime('%s', 'now'))
);

CREATE INDEX idx_ask_project_creator_id ON ask_project(creator_id, updated_ts DESC);

CREATE TABLE IF NOT EXISTS ask_conversation (
  id         INTEGER PRIMARY KEY AUTOINCREMENT,
  uid        TEXT    NOT NULL UNIQUE,
  creator_id INTEGER NOT NULL,
  topic      TEXT    NOT NULL DEFAULT '',
  project_id INTEGER NOT NULL DEFAULT 0,
  turns      TEXT    NOT NULL DEFAULT '[]',
  created_ts BIGINT  NOT NULL DEFAULT (strftime('%s', 'now')),
  updated_ts BIGINT  NOT NULL DEFAULT (strftime('%s', 'now'))
);

CREATE INDEX idx_ask_conversation_creator_id ON ask_conversation(creator_id, updated_ts DESC);
CREATE INDEX idx_ask_conversation_project_id ON ask_conversation(project_id);

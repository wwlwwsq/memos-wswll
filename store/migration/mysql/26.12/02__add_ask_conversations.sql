CREATE TABLE IF NOT EXISTS `ask_project` (
  `id`         INT          NOT NULL AUTO_INCREMENT PRIMARY KEY,
  `uid`        VARCHAR(256) NOT NULL UNIQUE,
  `creator_id` INT          NOT NULL,
  `title`      TEXT         NOT NULL,
  `memory`     LONGTEXT     NOT NULL,
  `created_ts` BIGINT       NOT NULL DEFAULT (UNIX_TIMESTAMP()),
  `updated_ts` BIGINT       NOT NULL DEFAULT (UNIX_TIMESTAMP())
);

CREATE INDEX `idx_ask_project_creator_id` ON `ask_project`(`creator_id`, `updated_ts` DESC);

CREATE TABLE IF NOT EXISTS `ask_conversation` (
  `id`         INT          NOT NULL AUTO_INCREMENT PRIMARY KEY,
  `uid`        VARCHAR(256) NOT NULL UNIQUE,
  `creator_id` INT          NOT NULL,
  `topic`      VARCHAR(256) NOT NULL DEFAULT '',
  `project_id` INT          NOT NULL DEFAULT 0,
  `turns`      LONGTEXT     NOT NULL,
  `created_ts` BIGINT       NOT NULL DEFAULT (UNIX_TIMESTAMP()),
  `updated_ts` BIGINT       NOT NULL DEFAULT (UNIX_TIMESTAMP())
);

CREATE INDEX `idx_ask_conversation_creator_id` ON `ask_conversation`(`creator_id`, `updated_ts` DESC);
CREATE INDEX `idx_ask_conversation_project_id` ON `ask_conversation`(`project_id`);

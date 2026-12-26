-- workspace is a name from NOTION_TOKENS, or the one that Notion gave. access and
-- refresh are sealed, and empty when the operator connected the chat.
CREATE TABLE IF NOT EXISTS notion_chats (
    chat TEXT PRIMARY KEY NOT NULL,
    workspace TEXT NOT NULL,
    access TEXT NOT NULL DEFAULT '',
    refresh TEXT NOT NULL DEFAULT ''
);

-- code is a hash, so that a copy of the database opens nothing. expires is in Unix
-- seconds.
CREATE TABLE IF NOT EXISTS notion_links (
    code TEXT PRIMARY KEY NOT NULL,
    chat TEXT NOT NULL,
    expires INTEGER NOT NULL
);

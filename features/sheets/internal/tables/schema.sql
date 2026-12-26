-- name is what the chat calls the sheet, and sheet is Google's ID of it.
CREATE TABLE IF NOT EXISTS sheets_connected (
    chat TEXT NOT NULL,
    name TEXT NOT NULL COLLATE NOCASE,
    sheet TEXT NOT NULL,
    PRIMARY KEY (chat, name)
);

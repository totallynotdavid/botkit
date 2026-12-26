-- The invite of each channel that the bot made.
CREATE TABLE IF NOT EXISTS whatsapp_channels (
    invite TEXT PRIMARY KEY
);

-- A promise is to make someone an admin of a group once they enter it. chat is the
-- community itself for an admin of all of it.
CREATE TABLE IF NOT EXISTS whatsapp_promises (
    chat TEXT NOT NULL,
    user TEXT NOT NULL,
    PRIMARY KEY (chat, user)
);

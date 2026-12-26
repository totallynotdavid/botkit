-- The community that each chat was in when the bot last saw it.
CREATE TABLE IF NOT EXISTS module_places (
    chat TEXT PRIMARY KEY,
    community TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS module_settings (
    community TEXT NOT NULL,
    module TEXT NOT NULL,
    key TEXT NOT NULL,
    value TEXT NOT NULL,
    PRIMARY KEY (community, module, key)
);

-- A row is a module that the operator switched off.
CREATE TABLE IF NOT EXISTS module_switches (
    module TEXT PRIMARY KEY
);

CREATE TABLE IF NOT EXISTS module_people (
    address TEXT PRIMARY KEY,
    name TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS module_vault (
    id INTEGER PRIMARY KEY CHECK (id = 1),
    salt BLOB NOT NULL
);

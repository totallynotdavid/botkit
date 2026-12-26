CREATE TABLE IF NOT EXISTS offered_roles (
    community TEXT NOT NULL,
    role TEXT NOT NULL,
    PRIMARY KEY (community, role)
);

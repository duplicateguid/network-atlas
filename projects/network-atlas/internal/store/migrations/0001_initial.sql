-- Times are Unix nanoseconds, and 0 is an unset time. To read one in a query:
-- datetime(last_seen / 1000000000, 'unixepoch').
-- Columns that end in _json hold a list or an object, or '' for none.

CREATE TABLE host (
    id        INTEGER PRIMARY KEY CHECK (id = 1),
    hostname  TEXT NOT NULL,
    kernel    TEXT NOT NULL,
    interface TEXT NOT NULL
) STRICT;

CREATE TABLE devices (
    id                TEXT PRIMARY KEY,
    mac               TEXT NOT NULL,
    private_mac       INTEGER NOT NULL,
    this_machine      INTEGER NOT NULL,
    gateway           INTEGER NOT NULL,
    known             INTEGER NOT NULL DEFAULT 0,
    state             TEXT NOT NULL,
    reach             TEXT NOT NULL,
    first_seen        INTEGER NOT NULL,
    last_seen         INTEGER NOT NULL,
    last_seen_by_json TEXT NOT NULL,
    peripherals_json  TEXT NOT NULL,
    missed_sweeps     INTEGER NOT NULL,
    evidence_hash     TEXT NOT NULL
) STRICT;

CREATE UNIQUE INDEX devices_mac ON devices (mac COLLATE NOCASE) WHERE mac <> '';

CREATE TABLE addresses (
    device_id  TEXT NOT NULL REFERENCES devices (id) ON DELETE CASCADE,
    position   INTEGER NOT NULL,
    ip         TEXT NOT NULL,
    family     TEXT NOT NULL,
    interface  TEXT NOT NULL,
    current    INTEGER NOT NULL,
    first_seen INTEGER NOT NULL,
    last_seen  INTEGER NOT NULL,
    PRIMARY KEY (device_id, position)
) STRICT, WITHOUT ROWID;

CREATE TABLE services (
    device_id  TEXT NOT NULL REFERENCES devices (id) ON DELETE CASCADE,
    position   INTEGER NOT NULL,
    name       TEXT NOT NULL,
    instance   TEXT NOT NULL,
    label      TEXT NOT NULL,
    protocol   TEXT NOT NULL,
    port       INTEGER NOT NULL,
    source     TEXT NOT NULL,
    exposure   TEXT NOT NULL,
    binds_json TEXT NOT NULL,
    process    TEXT NOT NULL,
    first_seen INTEGER NOT NULL,
    last_seen  INTEGER NOT NULL,
    PRIMARY KEY (device_id, position),
    UNIQUE (device_id, name, protocol, port)
) STRICT, WITHOUT ROWID;

-- AUTOINCREMENT keeps the ID of a removed fact from being given to another.
CREATE TABLE facts (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    device_id       TEXT NOT NULL REFERENCES devices (id) ON DELETE CASCADE,
    field           TEXT NOT NULL,
    source          TEXT NOT NULL,
    level           TEXT NOT NULL,
    port            INTEGER NOT NULL,
    value           TEXT NOT NULL,
    observed_at     INTEGER NOT NULL,
    detail          TEXT NOT NULL,
    suggestion_json TEXT NOT NULL,
    UNIQUE (device_id, field, source, level, port)
) STRICT;

CREATE TABLE evidence (
    device_id   TEXT NOT NULL REFERENCES devices (id) ON DELETE CASCADE,
    source      TEXT NOT NULL,
    source_file TEXT NOT NULL,
    tier        TEXT NOT NULL,
    observed_at INTEGER NOT NULL,
    text        TEXT NOT NULL,
    PRIMARY KEY (device_id, source)
) STRICT;

CREATE INDEX evidence_observed_at ON evidence (observed_at);

CREATE TABLE sightings (
    device_id TEXT NOT NULL REFERENCES devices (id) ON DELETE CASCADE,
    at        INTEGER NOT NULL,
    tier      TEXT NOT NULL,
    source    TEXT NOT NULL,
    address   TEXT NOT NULL,
    reach     TEXT NOT NULL,
    PRIMARY KEY (device_id, at, tier, source, address)
) STRICT, WITHOUT ROWID;

CREATE INDEX sightings_at ON sightings (at);

-- A change outlives its device, so device_id is not a foreign key.
CREATE TABLE changes (
    id           INTEGER PRIMARY KEY AUTOINCREMENT,
    at           INTEGER NOT NULL,
    kind         TEXT NOT NULL,
    device_id    TEXT NOT NULL,
    device_name  TEXT NOT NULL,
    this_machine INTEGER NOT NULL,
    vendor       TEXT NOT NULL,
    address      TEXT NOT NULL,
    seen_by_json TEXT NOT NULL,
    field        TEXT NOT NULL,
    from_value   TEXT NOT NULL,
    to_value     TEXT NOT NULL,
    service_json TEXT NOT NULL,
    away_seconds INTEGER NOT NULL
) STRICT;

CREATE INDEX changes_at ON changes (at);
CREATE INDEX changes_device ON changes (device_id, at);

CREATE TABLE scans (
    id            TEXT PRIMARY KEY,
    tier          TEXT NOT NULL,
    trigger       TEXT NOT NULL,
    status        TEXT NOT NULL,
    started_at    INTEGER NOT NULL,
    finished_at   INTEGER NOT NULL,
    duration_ms   INTEGER NOT NULL,
    progress_json TEXT NOT NULL,
    error         TEXT NOT NULL
) STRICT;

CREATE INDEX scans_started_at ON scans (started_at);

CREATE TABLE collector_states (
    name                 TEXT PRIMARY KEY,
    label                TEXT NOT NULL,
    tier                 TEXT NOT NULL,
    status               TEXT NOT NULL,
    last_run_at          INTEGER NOT NULL,
    duration_ms          INTEGER NOT NULL,
    summary              TEXT NOT NULL,
    consecutive_timeouts INTEGER NOT NULL,
    retry_after          INTEGER NOT NULL,
    source_file          TEXT NOT NULL,
    exit_code            INTEGER
) STRICT;

CREATE TABLE enrichments (
    device_id     TEXT PRIMARY KEY REFERENCES devices (id) ON DELETE CASCADE,
    evidence_hash TEXT NOT NULL,
    status        TEXT NOT NULL,
    updated_at    INTEGER NOT NULL,
    error         TEXT NOT NULL
) STRICT;

CREATE TABLE ai_runs (
    id              TEXT PRIMARY KEY,
    sent_at         INTEGER NOT NULL,
    finished_at     INTEGER NOT NULL,
    cli             TEXT NOT NULL,
    model           TEXT NOT NULL,
    device_ids_json TEXT NOT NULL,
    calls           INTEGER NOT NULL,
    error           TEXT NOT NULL
) STRICT;

CREATE INDEX ai_runs_sent_at ON ai_runs (sent_at);

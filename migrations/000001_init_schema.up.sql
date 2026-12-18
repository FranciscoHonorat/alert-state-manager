CREATE TABLE alerts (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    fingerprint TEXT NOT NULL CHECK (char_length(trim(fingerprint)) > 0),
    severity    TEXT NOT NULL CHECK (severity IN ('INFO', 'WARNING', 'CRITICAL')),
    payload     JSONB NOT NULL DEFAULT '{}'::jsonb,
    status      TEXT NOT NULL CHECK (status IN ('FIRING', 'RESOLVED')),
    received_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX ix_alerts_fingerprint_received_at ON alerts (fingerprint, received_at DESC);

CREATE TABLE incidents (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    fingerprint TEXT NOT NULL CHECK (char_length(trim(fingerprint)) > 0),
    title       TEXT NOT NULL CHECK (char_length(trim(title)) > 0),
    status      TEXT NOT NULL DEFAULT 'OPEN' CHECK (status IN ('OPEN', 'ACKED', 'RESOLVED')),
    severity    TEXT NOT NULL CHECK (severity IN ('INFO', 'WARNING', 'CRITICAL')),
    assigned_to TEXT,
    opened_at   TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    acked_at    TIMESTAMPTZ,
    resolved_at TIMESTAMPTZ,

    CONSTRAINT chk_incidents_state_timestamps CHECK (
        (status = 'OPEN'     AND acked_at IS NULL     AND resolved_at IS NULL) OR
        (status = 'ACKED'    AND acked_at IS NOT NULL AND resolved_at IS NULL) OR
        (status = 'RESOLVED' AND resolved_at IS NOT NULL)
    )
);

CREATE UNIQUE INDEX ux_incidents_active_fingerprint
    ON incidents (fingerprint)
    WHERE status IN ('OPEN', 'ACKED');

CREATE INDEX ix_incidents_status_opened_at ON incidents (status, opened_at DESC);

CREATE TABLE on_call_schedules (
    id        UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id   TEXT NOT NULL CHECK (char_length(trim(user_id)) > 0),
    team      TEXT NOT NULL CHECK (char_length(trim(team)) > 0),
    starts_at TIMESTAMPTZ NOT NULL,
    ends_at   TIMESTAMPTZ NOT NULL,

    CONSTRAINT chk_on_call_schedules_time_range CHECK (ends_at > starts_at)
);

CREATE INDEX ix_on_call_team_window ON on_call_schedules (team, starts_at, ends_at);

CREATE TABLE escalation_policies (
    id             UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    team           TEXT NOT NULL CHECK (char_length(trim(team)) > 0),
    step_order     INTEGER NOT NULL CHECK (step_order > 0),
    target_user_id TEXT NOT NULL CHECK (char_length(trim(target_user_id)) > 0),
    delay_seconds  INTEGER NOT NULL CHECK (delay_seconds >= 0),

    CONSTRAINT ux_escalation_team_step UNIQUE (team, step_order)
);

CREATE TABLE incident_events (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    incident_id UUID NOT NULL REFERENCES incidents(id) ON DELETE RESTRICT,
    event_type  TEXT NOT NULL CHECK (event_type IN ('OPENED', 'DEDUPLICATED', 'ACKED', 'ESCALATED', 'RESOLVED')),
    metadata    JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX ix_incident_events_incident_created ON incident_events (incident_id, created_at ASC);

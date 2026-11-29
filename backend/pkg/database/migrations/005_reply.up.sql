CREATE TABLE IF NOT EXISTS ticket_labels (
    id          UUID    PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id   UUID    NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    name        TEXT    NOT NULL,
    color       TEXT    NOT NULL DEFAULT '#6366f1',
    UNIQUE(tenant_id, name)
);

CREATE INDEX idx_ticket_labels_tenant ON ticket_labels(tenant_id);

CREATE TABLE IF NOT EXISTS tickets (
    id              UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id       UUID        NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,

    number          SERIAL,

    subject         TEXT        NOT NULL,
    status          TEXT        NOT NULL DEFAULT 'open'
                    CHECK (status IN ('open', 'pending', 'resolved', 'closed')),
    priority        TEXT        NOT NULL DEFAULT 'normal'
                    CHECK (priority IN ('low', 'normal', 'high', 'urgent')),

    customer_email  TEXT        NOT NULL,
    customer_name   TEXT,
    customer_user_id UUID       REFERENCES users(id) ON DELETE SET NULL,

    assignee_id     UUID        REFERENCES users(id) ON DELETE SET NULL,

    source          TEXT        NOT NULL DEFAULT 'web'
                    CHECK (source IN ('web', 'email', 'api', 'manual')),

    order_id        UUID        REFERENCES orders(id) ON DELETE SET NULL,

    first_response_at   TIMESTAMPTZ,

    sla_first_response_at TIMESTAMPTZ,

    resolved_at         TIMESTAMPTZ,

    sla_resolution_at   TIMESTAMPTZ,

    last_alerted_at     TIMESTAMPTZ,

    ai_draft_body       TEXT,
    ai_draft_confidence NUMERIC(3,2),
    ai_draft_generated_at TIMESTAMPTZ,

    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_tickets_tenant         ON tickets(tenant_id);
CREATE INDEX idx_tickets_status         ON tickets(tenant_id, status);
CREATE INDEX idx_tickets_assignee       ON tickets(assignee_id);
CREATE INDEX idx_tickets_customer_email ON tickets(tenant_id, customer_email);
CREATE INDEX idx_tickets_priority       ON tickets(tenant_id, priority, status);

CREATE TABLE IF NOT EXISTS ticket_label_assignments (
    ticket_id   UUID NOT NULL REFERENCES tickets(id) ON DELETE CASCADE,
    label_id    UUID NOT NULL REFERENCES ticket_labels(id) ON DELETE CASCADE,
    PRIMARY KEY (ticket_id, label_id)
);

CREATE TABLE IF NOT EXISTS ticket_messages (
    id              UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    ticket_id       UUID        NOT NULL REFERENCES tickets(id) ON DELETE CASCADE,

    author_type     TEXT        NOT NULL
                    CHECK (author_type IN ('customer', 'staff', 'system', 'ai')),
    author_id       UUID        REFERENCES users(id) ON DELETE SET NULL,
    author_email    TEXT,
    author_name     TEXT,

    body            TEXT        NOT NULL,
    body_html       TEXT,

    is_internal     BOOLEAN     NOT NULL DEFAULT false,

    email_message_id TEXT,
    email_in_reply_to TEXT,

    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_ticket_messages_ticket   ON ticket_messages(ticket_id);
CREATE INDEX idx_ticket_messages_email_id ON ticket_messages(email_message_id);

CREATE TABLE IF NOT EXISTS canned_responses (
    id          UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id   UUID        NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    name        TEXT        NOT NULL,
    shortcut    TEXT,
    body        TEXT        NOT NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE(tenant_id, shortcut)
);

CREATE INDEX idx_canned_responses_tenant ON canned_responses(tenant_id);

CREATE TABLE IF NOT EXISTS ticket_events (
    id          UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    ticket_id   UUID        NOT NULL REFERENCES tickets(id) ON DELETE CASCADE,
    user_id     UUID        REFERENCES users(id) ON DELETE SET NULL,
    event_type  TEXT        NOT NULL,

    metadata    JSONB       NOT NULL DEFAULT '{}',
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_ticket_events_ticket ON ticket_events(ticket_id);

ALTER TABLE ticket_labels            ENABLE ROW LEVEL SECURITY;
ALTER TABLE ticket_label_assignments ENABLE ROW LEVEL SECURITY;
ALTER TABLE tickets                  ENABLE ROW LEVEL SECURITY;
ALTER TABLE ticket_messages          ENABLE ROW LEVEL SECURITY;
ALTER TABLE canned_responses         ENABLE ROW LEVEL SECURITY;
ALTER TABLE ticket_events            ENABLE ROW LEVEL SECURITY;

CREATE POLICY tickets_isolation ON tickets
    USING (tenant_id = current_setting('app.current_tenant_id', true)::uuid);

CREATE POLICY ticket_labels_isolation ON ticket_labels
    USING (tenant_id = current_setting('app.current_tenant_id', true)::uuid);

CREATE POLICY ticket_label_assignments_isolation ON ticket_label_assignments
    USING (ticket_id IN (
        SELECT id FROM tickets
        WHERE tenant_id = current_setting('app.current_tenant_id', true)::uuid
    ));

CREATE POLICY ticket_messages_isolation ON ticket_messages
    USING (ticket_id IN (
        SELECT id FROM tickets
        WHERE tenant_id = current_setting('app.current_tenant_id', true)::uuid
    ));

CREATE POLICY canned_responses_isolation ON canned_responses
    USING (tenant_id = current_setting('app.current_tenant_id', true)::uuid);

CREATE POLICY ticket_events_isolation ON ticket_events
    USING (ticket_id IN (
        SELECT id FROM tickets
        WHERE tenant_id = current_setting('app.current_tenant_id', true)::uuid
    ));

CREATE TRIGGER tickets_updated_at
    BEFORE UPDATE ON tickets
    FOR EACH ROW EXECUTE FUNCTION update_updated_at();

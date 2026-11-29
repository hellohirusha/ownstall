CREATE TABLE IF NOT EXISTS email_templates (
    id              UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id       UUID        NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,

    name            TEXT        NOT NULL,
    slug            TEXT        NOT NULL,
    description     TEXT,

    subject         TEXT        NOT NULL,
    html_body       TEXT        NOT NULL,
    text_body       TEXT,
    preview_text    TEXT,

    variables       JSONB       NOT NULL DEFAULT '[]',

    is_system       BOOLEAN     NOT NULL DEFAULT false,

    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    UNIQUE(tenant_id, slug)
);

CREATE INDEX idx_email_templates_tenant ON email_templates(tenant_id);

CREATE TABLE IF NOT EXISTS email_campaigns (
    id              UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id       UUID        NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    template_id     UUID        REFERENCES email_templates(id) ON DELETE SET NULL,

    name            TEXT        NOT NULL,
    subject         TEXT        NOT NULL,

    recipient_type  TEXT        NOT NULL DEFAULT 'all'
                    CHECK (recipient_type IN ('all', 'tag', 'segment', 'manual')),
    recipient_filter JSONB      NOT NULL DEFAULT '{}',
    recipient_count INT         NOT NULL DEFAULT 0,

    status          TEXT        NOT NULL DEFAULT 'draft'
                    CHECK (status IN ('draft', 'scheduled', 'sending', 'sent', 'cancelled', 'failed')),
    scheduled_at    TIMESTAMPTZ,
    started_at      TIMESTAMPTZ,
    completed_at    TIMESTAMPTZ,

    sent_count      INT         NOT NULL DEFAULT 0,
    delivered_count INT         NOT NULL DEFAULT 0,
    opened_count    INT         NOT NULL DEFAULT 0,
    clicked_count   INT         NOT NULL DEFAULT 0,
    bounced_count   INT         NOT NULL DEFAULT 0,
    unsubscribed_count INT      NOT NULL DEFAULT 0,

    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_campaigns_tenant   ON email_campaigns(tenant_id);
CREATE INDEX idx_campaigns_status   ON email_campaigns(tenant_id, status);
CREATE INDEX idx_campaigns_schedule ON email_campaigns(scheduled_at)
    WHERE status = 'scheduled';

CREATE TABLE IF NOT EXISTS email_logs (
    id              UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id       UUID        NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    campaign_id     UUID        REFERENCES email_campaigns(id) ON DELETE SET NULL,
    template_id     UUID        REFERENCES email_templates(id) ON DELETE SET NULL,

    to_email        TEXT        NOT NULL,
    to_name         TEXT,

    subject         TEXT        NOT NULL,
    resend_message_id TEXT,

    status          TEXT        NOT NULL DEFAULT 'queued'
                    CHECK (status IN (
                        'queued', 'sent', 'delivered',
                        'opened', 'clicked', 'bounced',
                        'complained', 'unsubscribed', 'failed'
                    )),

    opened_at       TIMESTAMPTZ,
    clicked_at      TIMESTAMPTZ,
    bounced_at      TIMESTAMPTZ,
    complained_at   TIMESTAMPTZ,

    clicked_url     TEXT,

    error_message   TEXT,

    order_id        UUID        REFERENCES orders(id) ON DELETE SET NULL,

    sent_at         TIMESTAMPTZ,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_email_logs_tenant    ON email_logs(tenant_id);
CREATE INDEX idx_email_logs_campaign  ON email_logs(campaign_id);
CREATE INDEX idx_email_logs_email     ON email_logs(to_email);
CREATE INDEX idx_email_logs_status    ON email_logs(tenant_id, status);
CREATE INDEX idx_email_logs_resend_id ON email_logs(resend_message_id);

CREATE TABLE IF NOT EXISTS email_suppressions (
    id          UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id   UUID        NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    email       TEXT        NOT NULL,
    reason      TEXT        NOT NULL
                CHECK (reason IN ('bounce', 'complaint', 'unsubscribe', 'manual')),
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE(tenant_id, email)
);

CREATE INDEX idx_suppressions_tenant_email ON email_suppressions(tenant_id, email);

ALTER TABLE email_templates   ENABLE ROW LEVEL SECURITY;
ALTER TABLE email_campaigns   ENABLE ROW LEVEL SECURITY;
ALTER TABLE email_logs        ENABLE ROW LEVEL SECURITY;
ALTER TABLE email_suppressions ENABLE ROW LEVEL SECURITY;

CREATE POLICY email_templates_isolation ON email_templates
    USING (tenant_id = current_setting('app.current_tenant_id', true)::uuid);

CREATE POLICY email_campaigns_isolation ON email_campaigns
    USING (tenant_id = current_setting('app.current_tenant_id', true)::uuid);

CREATE POLICY email_logs_isolation ON email_logs
    USING (tenant_id = current_setting('app.current_tenant_id', true)::uuid);

CREATE POLICY suppressions_isolation ON email_suppressions
    USING (tenant_id = current_setting('app.current_tenant_id', true)::uuid);

CREATE TRIGGER email_templates_updated_at
    BEFORE UPDATE ON email_templates
    FOR EACH ROW EXECUTE FUNCTION update_updated_at();

CREATE TRIGGER email_campaigns_updated_at
    BEFORE UPDATE ON email_campaigns
    FOR EACH ROW EXECUTE FUNCTION update_updated_at();

CREATE TABLE IF NOT EXISTS ab_test_events (
    id              UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id       UUID        NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    product_id      UUID        NOT NULL REFERENCES products(id) ON DELETE CASCADE,
    variant         TEXT        NOT NULL,
    session_id      TEXT        NOT NULL,
    event_type      TEXT        NOT NULL
                    CHECK (event_type IN ('impression', 'cart_add', 'purchase')),
    converted_at    TIMESTAMPTZ,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_ab_events_product ON ab_test_events(product_id, variant);
CREATE INDEX idx_ab_events_session ON ab_test_events(session_id);
CREATE INDEX idx_ab_events_tenant  ON ab_test_events(tenant_id, created_at);

CREATE EXTENSION IF NOT EXISTS vector;

CREATE TABLE IF NOT EXISTS product_embeddings (
    id          UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    product_id  UUID        NOT NULL REFERENCES products(id) ON DELETE CASCADE,
    tenant_id   UUID        NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    embedding   vector(256) NOT NULL,
    source_text TEXT        NOT NULL,
    model       TEXT        NOT NULL DEFAULT 'lexical-hash-v1',
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE(product_id)
);

CREATE INDEX idx_product_embeddings_vector
    ON product_embeddings
    USING hnsw (embedding vector_cosine_ops);

CREATE INDEX idx_product_embeddings_tenant ON product_embeddings(tenant_id);

CREATE TABLE IF NOT EXISTS ai_logs (
    id              UUID        PRIMARY KEY DEFAULT gen_random_uuid(),

    tenant_id       UUID        REFERENCES tenants(id) ON DELETE SET NULL,
    feature         TEXT        NOT NULL,
    model           TEXT        NOT NULL,
    input_tokens    INT         NOT NULL DEFAULT 0,
    output_tokens   INT         NOT NULL DEFAULT 0,
    cost_usd        NUMERIC(10,6) NOT NULL DEFAULT 0,
    latency_ms      INT         NOT NULL DEFAULT 0,
    success         BOOLEAN     NOT NULL DEFAULT true,
    error_message   TEXT,
    reference_id    TEXT,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_ai_logs_tenant  ON ai_logs(tenant_id, created_at);
CREATE INDEX idx_ai_logs_feature ON ai_logs(feature, created_at);
CREATE INDEX idx_ai_logs_created ON ai_logs(created_at);

CREATE TABLE IF NOT EXISTS image_qa_results (
    id              UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id       UUID        NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    product_id      UUID        NOT NULL REFERENCES products(id) ON DELETE CASCADE,
    image_url       TEXT        NOT NULL,
    quality_score   NUMERIC(3,2) NOT NULL,
    issues          TEXT[]      NOT NULL DEFAULT '{}',
    suggestion      TEXT,
    passed          BOOLEAN     NOT NULL DEFAULT false,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    UNIQUE(product_id, image_url)
);

CREATE INDEX idx_image_qa_product ON image_qa_results(product_id);
CREATE INDEX idx_image_qa_tenant  ON image_qa_results(tenant_id);

ALTER TABLE ab_test_events     ENABLE ROW LEVEL SECURITY;
ALTER TABLE product_embeddings ENABLE ROW LEVEL SECURITY;
ALTER TABLE ai_logs            ENABLE ROW LEVEL SECURITY;
ALTER TABLE image_qa_results   ENABLE ROW LEVEL SECURITY;

CREATE POLICY ab_test_events_isolation ON ab_test_events
    USING (tenant_id = current_setting('app.current_tenant_id', true)::uuid);

CREATE POLICY product_embeddings_isolation ON product_embeddings
    USING (tenant_id = current_setting('app.current_tenant_id', true)::uuid);

CREATE POLICY image_qa_results_isolation ON image_qa_results
    USING (tenant_id = current_setting('app.current_tenant_id', true)::uuid);

CREATE POLICY ai_logs_isolation ON ai_logs
    USING (
        tenant_id IS NULL
        OR tenant_id = current_setting('app.current_tenant_id', true)::uuid
    );

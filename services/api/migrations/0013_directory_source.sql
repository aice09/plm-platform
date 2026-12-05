-- ORG-4 step B (ADR-0021): the directory source, as an administrator configures it. One row at most (the fixed
-- id). No row means the source is the deploy-time PLM_TALAAN_* adapter. The bind password is stored only as
-- ciphertext under PLM_SECRETS_KEY (password_key_id names the key that sealed it); no column holds it in clear.
-- Idempotent: safe to apply again.

CREATE TABLE IF NOT EXISTS directory_source (
    id                  smallint PRIMARY KEY DEFAULT 1 CHECK (id = 1),
    mode                text NOT NULL CHECK (mode IN ('ldap', 'local')),
    url                 text NOT NULL DEFAULT '',
    bind_dn             text NOT NULL DEFAULT '',
    base_dn             text NOT NULL DEFAULT '',
    ca_pem              text NOT NULL DEFAULT '',
    password_ciphertext bytea,
    password_key_id     text NOT NULL DEFAULT '',
    updated_at          timestamptz NOT NULL,
    updated_by          jsonb NOT NULL,
    CHECK ((password_ciphertext IS NULL) = (password_key_id = ''))
);

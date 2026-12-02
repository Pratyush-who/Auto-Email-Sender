-- 000003_mail_accounts.up.sql
-- Multiple Gmail accounts and a stored mailbox history for reply tracking.

CREATE TABLE IF NOT EXISTS mail_accounts (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    email TEXT NOT NULL UNIQUE,
    auth_type TEXT NOT NULL CHECK (auth_type IN ('oauth', 'app_password')),
    secret_enc TEXT NOT NULL DEFAULT '',        -- encrypted refresh token or app password
    access_token_enc TEXT NOT NULL DEFAULT '',
    token_expiry TIMESTAMPTZ,
    client_id TEXT NOT NULL DEFAULT '',         -- empty = the client from server env
    client_secret_enc TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'error', 'disconnected')),
    last_error TEXT NOT NULL DEFAULT '',
    last_synced_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- Carry over the account that was connected before multi-account support.
INSERT INTO mail_accounts (email, auth_type, secret_enc)
SELECT LOWER(value->>'account_email'), 'oauth', value->>'encrypted_refresh_token'
FROM settings
WHERE key = 'google_oauth'
  AND COALESCE(value->>'account_email', '') <> ''
  AND COALESCE(value->>'encrypted_refresh_token', '') <> ''
ON CONFLICT (email) DO NOTHING;

ALTER TABLE outreach ADD COLUMN IF NOT EXISTS account_id UUID REFERENCES mail_accounts(id) ON DELETE SET NULL;
ALTER TABLE outreach ADD COLUMN IF NOT EXISTS rfc_message_id TEXT NOT NULL DEFAULT '';

-- Everything sent so far went out through that single account.
UPDATE outreach SET account_id = (SELECT id FROM mail_accounts ORDER BY created_at LIMIT 1)
WHERE sent_at IS NOT NULL AND account_id IS NULL;

DELETE FROM settings WHERE key = 'google_oauth' AND EXISTS (SELECT 1 FROM mail_accounts);

CREATE INDEX IF NOT EXISTS idx_outreach_account_sent ON outreach(account_id, sent_at);

CREATE TABLE IF NOT EXISTS mail_messages (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    account_id UUID NOT NULL REFERENCES mail_accounts(id) ON DELETE CASCADE,
    outreach_id UUID NOT NULL REFERENCES outreach(id) ON DELETE CASCADE,
    gmail_message_id TEXT NOT NULL,
    gmail_thread_id TEXT NOT NULL DEFAULT '',
    rfc_message_id TEXT NOT NULL DEFAULT '',
    kind TEXT NOT NULL CHECK (kind IN ('reply', 'auto', 'bounce', 'sent')),
    from_addr TEXT NOT NULL DEFAULT '',
    reply_to TEXT NOT NULL DEFAULT '',
    to_addr TEXT NOT NULL DEFAULT '',
    subject TEXT NOT NULL DEFAULT '',
    body TEXT NOT NULL DEFAULT '',
    received_at TIMESTAMPTZ NOT NULL,
    is_read BOOLEAN NOT NULL DEFAULT FALSE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (account_id, gmail_message_id)
);

CREATE INDEX IF NOT EXISTS idx_mail_messages_outreach ON mail_messages(outreach_id);

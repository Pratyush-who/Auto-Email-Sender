-- 000003_mail_accounts.down.sql
INSERT INTO settings (key, value)
SELECT 'google_oauth', jsonb_build_object(
    'account_email', email,
    'encrypted_refresh_token', secret_enc,
    'access_token', '',
    'expiry', '1970-01-01T00:00:00Z')
FROM mail_accounts
WHERE auth_type = 'oauth' AND secret_enc <> '' AND client_id = ''
ORDER BY created_at
LIMIT 1
ON CONFLICT (key) DO NOTHING;

DROP TABLE IF EXISTS mail_messages;
DROP INDEX IF EXISTS idx_outreach_account_sent;
ALTER TABLE outreach DROP COLUMN IF EXISTS account_id;
ALTER TABLE outreach DROP COLUMN IF EXISTS rfc_message_id;
DROP TABLE IF EXISTS mail_accounts;

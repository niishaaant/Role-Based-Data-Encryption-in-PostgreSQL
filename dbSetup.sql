-- Enable pgcrypto for encryption
CREATE EXTENSION IF NOT EXISTS pgcrypto;

-- Main table with encrypted fields
CREATE TABLE trades (
  trade_id        SERIAL PRIMARY KEY,
  user_id         INT NOT NULL,
  symbol          TEXT NOT NULL,
  quantity        INT NOT NULL,
  price           NUMERIC NOT NULL,
  aadhar_encrypted   BYTEA NOT NULL,
  pan_encrypted   BYTEA NOT NULL,
  created_at      TIMESTAMPTZ DEFAULT now()
);

-- Table to map roles to the fields they can decrypt
CREATE TABLE field_access (
  role_name TEXT NOT NULL,
  field_name TEXT NOT NULL
);

-- Sample entries for role-based access
INSERT INTO field_access (role_name, field_name) VALUES
  ('admin_role', 'aadhar'),
  ('admin_role', 'pan'),
  ('compliance_role', 'pan'),
  ('fraud_role', 'aadhar');

-- Function to check if current user can decrypt a given field
CREATE OR REPLACE FUNCTION can_decrypt(field TEXT)
RETURNS BOOLEAN AS $$
BEGIN
  RETURN EXISTS (
    SELECT 1 FROM field_access
    WHERE role_name = current_role AND field_name = field
  );
END;
$$ LANGUAGE plpgsql SECURITY INVOKER;

-- Trigger function to encrypt sensitive fields before insert/update
CREATE OR REPLACE FUNCTION encrypt_trade_sensitive()
RETURNS TRIGGER LANGUAGE plpgsql AS $$
DECLARE
  dek TEXT := current_setting('app.current_dek');
BEGIN
  IF TG_OP IN ('INSERT', 'UPDATE') THEN
    NEW.aadhar_encrypted := pgp_sym_encrypt(NEW.aadhar_encrypted::TEXT, dek);
    NEW.pan_encrypted := pgp_sym_encrypt(NEW.pan_encrypted::TEXT, dek);
  END IF;
  RETURN NEW;
END;
$$;

-- Trigger to call encryption logic on insert/update
CREATE TRIGGER trg_encrypt_trade
  BEFORE INSERT OR UPDATE ON trades
  FOR EACH ROW
  EXECUTE FUNCTION encrypt_trade_sensitive();

-- View that dynamically decrypts columns based on role access
CREATE OR REPLACE VIEW trades_secure AS
SELECT trades.trade_id,
    trades.user_id,
    trades.symbol,
    trades.quantity,
    trades.price,
        CASE
            WHEN can_decrypt('aadhar'::text) THEN convert_from(pgp_sym_decrypt(trades.aadhar_encrypted, current_setting('app.current_dek'::text))::bytea, 'UTF8'::name)
            ELSE '[REDACTED]'::text
        END AS aadhar,
        CASE
            WHEN can_decrypt('pan'::text) THEN convert_from(pgp_sym_decrypt(trades.pan_encrypted, current_setting('app.current_dek'::text))::bytea, 'UTF8'::name)
            ELSE '[REDACTED]'::text
        END AS pan,
    trades.created_at
   FROM trades;

-- Grant access to the secure view and access-check function
GRANT SELECT ON trades_secure TO admin_role, compliance_role, fraud_role, reporting_role;
GRANT EXECUTE ON FUNCTION can_decrypt(TEXT) TO PUBLIC;

-- Optional: grant raw table access (e.g., for low-privilege reporting)
GRANT SELECT ON trades TO reporting_role;

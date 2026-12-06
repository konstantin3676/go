-- +goose Up

CREATE SCHEMA auth;

CREATE TABLE auth.accounts (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    username TEXT COLLATE "C" NOT NULL UNIQUE
        CHECK (username ~ '^[a-z0-9._-]{3,64}$'),
    password_hash TEXT NOT NULL
        CHECK (password_hash ~ '^\$argon2id\$v=[0-9]+\$m=[0-9]+,t=[0-9]+,p=[0-9]+\$[A-Za-z0-9+/]+\$[A-Za-z0-9+/]+$'),
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);

-- +goose StatementBegin
CREATE FUNCTION auth.reject_account_id_change() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    RAISE check_violation USING MESSAGE = 'account ID is immutable';
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER accounts_immutable_id
    AFTER UPDATE ON auth.accounts
    FOR EACH ROW WHEN (OLD.id IS DISTINCT FROM NEW.id)
    EXECUTE FUNCTION auth.reject_account_id_change();

-- +goose Down

DROP TABLE auth.accounts;
DROP FUNCTION auth.reject_account_id_change();
DROP SCHEMA auth;

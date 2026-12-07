-- This project has not been released. Discard old external licenses, without
-- deleting users, roles, releases, or other application data.
DROP TABLE licenses;
CREATE TABLE license_plans (
 id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
 name varchar(64) NOT NULL UNIQUE CHECK(length(name)>0),
 description text NOT NULL DEFAULT '',
 duration_days integer CHECK(duration_days BETWEEN 1 AND 36500),
 updates_days integer CHECK(updates_days BETWEEN 1 AND 36500),
 max_devices integer CHECK(max_devices BETWEEN 1 AND 100),
 features text[] NOT NULL DEFAULT '{}',
 enabled boolean NOT NULL DEFAULT true,
 created_at timestamptz NOT NULL DEFAULT now(),
 updated_at timestamptz NOT NULL DEFAULT now()
);
INSERT INTO license_plans(name,description,duration_days,updates_days,max_devices)
VALUES ('Lifetime','Unlimited license duration',NULL,NULL,3),
       ('Trial','Seven-day trial',7,7,1);
CREATE TABLE licenses (
 id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
 user_id bigint NOT NULL REFERENCES users(id),
 plan_id bigint NOT NULL REFERENCES license_plans(id),
 status varchar(12) NOT NULL DEFAULT 'active' CHECK(status IN ('active','suspended','revoked')),
 expires_at timestamptz,
 updates_until timestamptz,
 max_devices integer CHECK(max_devices BETWEEN 1 AND 100),
 features text[] NOT NULL DEFAULT '{}',
 created_at timestamptz NOT NULL DEFAULT now(),
 updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX licenses_user ON licenses(user_id,status);
CREATE TABLE license_activations (
 id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
 license_id bigint NOT NULL REFERENCES licenses(id) ON DELETE CASCADE,
 public_key bytea NOT NULL CHECK(octet_length(public_key)=32),
 label varchar(128) NOT NULL,
 platform varchar(16) NOT NULL CHECK(platform IN ('windows','android','linux','macos')),
 revoked_at timestamptz,
 last_seen_at timestamptz NOT NULL DEFAULT now(),
 token_hash bytea UNIQUE,
 token_expires_at timestamptz,
 created_at timestamptz NOT NULL DEFAULT now(),
 updated_at timestamptz NOT NULL DEFAULT now(),
 UNIQUE(license_id,public_key),
 CHECK ((token_hash IS NULL) = (token_expires_at IS NULL))
);
CREATE INDEX license_activations_active ON license_activations(license_id) WHERE revoked_at IS NULL;
CREATE TABLE license_challenges (
 challenge_hash bytea PRIMARY KEY,
 user_id bigint NOT NULL REFERENCES users(id) ON DELETE CASCADE,
 license_id bigint NOT NULL REFERENCES licenses(id) ON DELETE CASCADE,
 expires_at timestamptz NOT NULL,
 created_at timestamptz NOT NULL DEFAULT now(),
 updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX license_challenges_expiry ON license_challenges(expires_at);
CREATE TABLE license_events (
 id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
 license_id bigint NOT NULL REFERENCES licenses(id) ON DELETE CASCADE,
 actor_id bigint REFERENCES users(id),
 action varchar(64) NOT NULL,
 detail text NOT NULL DEFAULT '',
 created_at timestamptz NOT NULL DEFAULT now(),
 updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX license_events_license ON license_events(license_id,id DESC);
CREATE FUNCTION prevent_license_owner_change() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF NEW.user_id<>OLD.user_id THEN RAISE EXCEPTION 'License ownership is immutable'; END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER license_owner_immutable BEFORE UPDATE OF user_id ON licenses
 FOR EACH ROW EXECUTE FUNCTION prevent_license_owner_change();
DO $$
DECLARE t text;
BEGIN
 FOREACH t IN ARRAY ARRAY['license_plans','licenses','license_activations','license_challenges','license_events'] LOOP
  EXECUTE format('CREATE TRIGGER touch_updated_at BEFORE UPDATE ON %I FOR EACH ROW EXECUTE FUNCTION set_updated_at()',t);
 END LOOP;
END $$;

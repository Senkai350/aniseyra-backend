CREATE TABLE users (
 id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
 login varchar(64) NOT NULL UNIQUE CHECK(login ~ '^[a-z0-9_.-]{3,64}$'),
 password_hash text NOT NULL,
 license_subject text NOT NULL UNIQUE,
 deleted_at timestamptz,
 created_at timestamptz NOT NULL DEFAULT now(),
 updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE roles (
 id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
 name varchar(64) NOT NULL UNIQUE,
 created_at timestamptz NOT NULL DEFAULT now(),
 updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE permissions (
 name varchar(64) PRIMARY KEY,
 created_at timestamptz NOT NULL DEFAULT now(),
 updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE user_roles (
 user_id bigint REFERENCES users(id) ON DELETE CASCADE,
 role_id bigint REFERENCES roles(id) ON DELETE CASCADE,
 created_at timestamptz NOT NULL DEFAULT now(),
 updated_at timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY(user_id,role_id)
);
CREATE TABLE role_permissions (
 role_id bigint REFERENCES roles(id) ON DELETE CASCADE,
 permission_name varchar(64) REFERENCES permissions(name) ON DELETE CASCADE,
 created_at timestamptz NOT NULL DEFAULT now(),
 updated_at timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY(role_id,permission_name)
);
CREATE TABLE sessions (
 token_hash bytea PRIMARY KEY,
 user_id bigint NOT NULL REFERENCES users(id) ON DELETE CASCADE,
 expires_at timestamptz NOT NULL,
 created_at timestamptz NOT NULL DEFAULT now(),
 updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX sessions_expiry ON sessions(expires_at);
CREATE TABLE releases (
 id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
 version varchar(64) NOT NULL UNIQUE,
 patch_notes text NOT NULL,
 description text NOT NULL,
 author_id bigint REFERENCES users(id),
 author varchar(64) NOT NULL,
 status varchar(12) NOT NULL DEFAULT 'draft' CHECK(status IN ('draft','published')),
 published_at timestamptz,
 created_at timestamptz NOT NULL DEFAULT now(),
 updated_at timestamptz NOT NULL DEFAULT now(),
 CHECK ((status = 'published') = (published_at IS NOT NULL))
);
CREATE INDEX release_status ON releases(status,published_at DESC);
CREATE TABLE release_builds (
 id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
 release_id bigint NOT NULL REFERENCES releases(id) ON DELETE CASCADE,
 platform varchar(16) NOT NULL CHECK(platform IN ('windows','android','linux','macos')),
 architecture varchar(16) NOT NULL CHECK(architecture IN ('x64','arm64','x86','arm')),
 kind varchar(16) NOT NULL CHECK(kind IN ('apk','aab','exe','msi','zip','appimage','deb','dmg','tar.gz')),
 file_name varchar(255) NOT NULL,
 storage_key varchar(64) NOT NULL UNIQUE,
 size bigint NOT NULL CHECK(size>0),
 sha256 char(64) NOT NULL CHECK(sha256 ~ '^[a-f0-9]{64}$'),
 signature text NOT NULL DEFAULT '',
 created_at timestamptz NOT NULL DEFAULT now(),
 updated_at timestamptz NOT NULL DEFAULT now(),
 UNIQUE(release_id,platform,architecture,kind)
);
CREATE TABLE licenses (
 id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
 user_id bigint NOT NULL REFERENCES users(id),
 external_id text NOT NULL UNIQUE,
 plan_id text NOT NULL,
 key_hash bytea NOT NULL UNIQUE,
 encrypted_key bytea NOT NULL,
 enabled boolean NOT NULL DEFAULT true,
 created_at timestamptz NOT NULL DEFAULT now(),
 updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX licenses_user ON licenses(user_id) WHERE enabled;
CREATE FUNCTION set_updated_at() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN NEW.updated_at=now(); RETURN NEW; END $$;
DO $$
DECLARE t text;
BEGIN
 FOREACH t IN ARRAY ARRAY['schema_migrations','users','roles','permissions','user_roles','role_permissions','sessions','releases','release_builds','licenses'] LOOP
  EXECUTE format('CREATE TRIGGER touch_updated_at BEFORE UPDATE ON %I FOR EACH ROW EXECUTE FUNCTION set_updated_at()',t);
 END LOOP;
END $$;
INSERT INTO roles(name) VALUES ('admin'),('user');
INSERT INTO permissions(name) VALUES ('users.read'),('users.write'),('roles.read'),('roles.write'),('releases.write'),('licenses.manage');
INSERT INTO role_permissions(role_id,permission_name) SELECT r.id,p.name FROM roles r CROSS JOIN permissions p WHERE r.name='admin';

CREATE TABLE sync_state (
 user_id bigint PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
 revision bigint NOT NULL DEFAULT 0 CHECK(revision >= 0),
 entries jsonb NOT NULL DEFAULT '{}'::jsonb CHECK(jsonb_typeof(entries)='object'),
 updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE sync_devices (
 user_id bigint NOT NULL REFERENCES users(id) ON DELETE CASCADE,
 device_id text NOT NULL,
 platform text NOT NULL,
 last_seen_at timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY(user_id,device_id)
);
CREATE TABLE sync_snapshots (
 user_id bigint NOT NULL REFERENCES users(id) ON DELETE CASCADE,
 revision bigint NOT NULL,
 entries jsonb NOT NULL CHECK(jsonb_typeof(entries)='object'),
 created_at timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY(user_id,revision)
);
CREATE TABLE sync_operations (
 user_id bigint NOT NULL REFERENCES users(id) ON DELETE CASCADE,
 device_id text NOT NULL,
 operation_id text NOT NULL,
 revision bigint NOT NULL,
 created_at timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY(user_id,device_id,operation_id)
);
CREATE INDEX sync_operations_expiry ON sync_operations(user_id,created_at);

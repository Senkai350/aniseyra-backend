ALTER TABLE users ADD COLUMN nickname varchar(64) NOT NULL DEFAULT '',
 ADD COLUMN about_me varchar(1000) NOT NULL DEFAULT '',
 ADD COLUMN presence varchar(12) NOT NULL DEFAULT 'online' CHECK(presence IN ('online','idle','dnd','invisible')),
 ADD COLUMN share_activity boolean NOT NULL DEFAULT false;
CREATE TABLE user_relationships (
 low_id bigint NOT NULL REFERENCES users(id) ON DELETE CASCADE,
 high_id bigint NOT NULL REFERENCES users(id) ON DELETE CASCADE,
 requester_id bigint NOT NULL REFERENCES users(id),
 accepted boolean NOT NULL DEFAULT false,
 created_at timestamptz NOT NULL DEFAULT now(),
 updated_at timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY(low_id,high_id),
 CHECK(low_id<high_id AND requester_id IN(low_id,high_id))
);
CREATE TABLE user_blocks (
 user_id bigint NOT NULL REFERENCES users(id) ON DELETE CASCADE,
 target_id bigint NOT NULL REFERENCES users(id) ON DELETE CASCADE,
 created_at timestamptz NOT NULL DEFAULT now(),updated_at timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY(user_id,target_id),CHECK(user_id<>target_id)
);
CREATE TABLE user_notes (
 user_id bigint NOT NULL REFERENCES users(id) ON DELETE CASCADE,
 target_id bigint NOT NULL REFERENCES users(id) ON DELETE CASCADE,
 note varchar(1000) NOT NULL,
 created_at timestamptz NOT NULL DEFAULT now(),updated_at timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY(user_id,target_id),CHECK(user_id<>target_id)
);
CREATE TABLE user_media (
 user_id bigint NOT NULL REFERENCES users(id) ON DELETE CASCADE,
 kind varchar(8) NOT NULL CHECK(kind IN('avatar','banner')),
 data bytea NOT NULL CHECK(octet_length(data)<=4194304),
 mime varchar(16) NOT NULL CHECK(mime IN('image/png','image/jpeg')),
 created_at timestamptz NOT NULL DEFAULT now(),updated_at timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY(user_id,kind)
);
CREATE TABLE user_presence (
 user_id bigint PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
 activity_title varchar(256) NOT NULL DEFAULT '',
 episode varchar(64) NOT NULL DEFAULT '',
 expires_at timestamptz NOT NULL,
 created_at timestamptz NOT NULL DEFAULT now(),updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX user_relationships_high ON user_relationships(high_id);
CREATE INDEX user_blocks_target ON user_blocks(target_id);
DO $$ DECLARE t text; BEGIN
 FOREACH t IN ARRAY ARRAY['user_relationships','user_blocks','user_notes','user_media','user_presence'] LOOP
 EXECUTE format('CREATE TRIGGER touch_updated_at BEFORE UPDATE ON %I FOR EACH ROW EXECUTE FUNCTION set_updated_at()',t);
 END LOOP;
END $$;

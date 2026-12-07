ALTER TABLE roles ADD COLUMN color varchar(7) NOT NULL DEFAULT '#8b8b94' CHECK(color ~ '^#[0-9a-fA-F]{6}$');
UPDATE roles SET color='#a78bfa' WHERE name='admin';
ALTER TABLE user_presence ADD COLUMN activity_source varchar(128) NOT NULL DEFAULT '',
 ADD COLUMN activity_dub varchar(128) NOT NULL DEFAULT '',
 ADD COLUMN activity_poster_url varchar(2048) NOT NULL DEFAULT '';

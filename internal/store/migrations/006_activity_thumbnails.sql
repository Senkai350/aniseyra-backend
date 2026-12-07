ALTER TABLE user_presence ADD COLUMN activity_poster_data bytea CHECK(octet_length(activity_poster_data)<=131072);
-- Never disclose previously submitted third-party URLs to other accounts.
UPDATE user_presence SET activity_poster_url='';

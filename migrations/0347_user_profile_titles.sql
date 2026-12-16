-- Apply before deploying code that reads titles.
ALTER TABLE user_profiles
    ADD COLUMN titles text[] NOT NULL DEFAULT '{}';

ALTER TABLE user_profiles
    ADD CONSTRAINT user_profiles_titles_cap CHECK (cardinality(titles) <= 5) NOT VALID;

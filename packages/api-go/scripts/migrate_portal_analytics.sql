-- Migration: Portal analytics (readpanda-mobile specs/portal-analytics).
-- Run against your PostgreSQL database before deploying the API that
-- records activity.
--
-- Re-runnable. Nothing is backfilled: activity and start dates from before
-- this weren't recorded, and the portal shows those weeks as not tracked
-- (R2.2, R6.4).

-- Which days each reader read or posted (R1). Only the account and the
-- day (R1.4), once a day; it goes with the account.
CREATE TABLE IF NOT EXISTS public.reader_activity (
    user_id uuid NOT NULL,
    day date NOT NULL,
    CONSTRAINT reader_activity_pkey PRIMARY KEY (user_id, day),
    CONSTRAINT reader_activity_user_id_fkey FOREIGN KEY (user_id) REFERENCES public.users(uuid) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS reader_activity_day_idx ON public.reader_activity USING btree (day);

-- Closed to Supabase's Data API, like every other table.
ALTER TABLE public.reader_activity ENABLE ROW LEVEL SECURITY;

-- When a reader started a book (R2). Added without a default so rows that
-- already exist stay NULL, "started before tracking" (R2.2); new rows then
-- get the time they're inserted (R2.1).
ALTER TABLE public.reading_progress ADD COLUMN IF NOT EXISTS started_at timestamp without time zone;
ALTER TABLE public.reading_progress ALTER COLUMN started_at SET DEFAULT CURRENT_TIMESTAMP;

-- New readers per book per week, comments per book per week, signups per
-- week.
CREATE INDEX IF NOT EXISTS reading_progress_book_started_idx ON public.reading_progress USING btree (book_id, started_at);
CREATE INDEX IF NOT EXISTS book_comments_book_created_idx ON public.book_comments USING btree (book_id, created_at);
CREATE INDEX IF NOT EXISTS users_created_at_idx ON public.users USING btree (created_at);

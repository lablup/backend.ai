-- +goose Up

-- A change made with no principal (a worker) has actor_type 'worker' and no actor_id. A change made by a user has
-- both. The rows written before have a NULL actor_type for a worker.
UPDATE public.transition_history SET actor_type = 'worker' WHERE actor_type IS NULL;

ALTER TABLE public.transition_history ALTER COLUMN actor_type SET NOT NULL;

ALTER TABLE public.transition_history ADD CONSTRAINT ck_transition_history_actor_id CHECK ((actor_type = 'user') = (actor_id IS NOT NULL));

-- The category names the field of the target a row is about: 'request' is 'desired_state' and 'lifecycle' is 'state'.
-- A row of the old 'health' category has no counterpart, so the migration stops when one exists.
ALTER TABLE public.transition_history DROP CONSTRAINT ck_transition_history_category;

-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM public.transition_history WHERE category = 'health') THEN
        RAISE EXCEPTION 'transition_history has rows of the health category, which has no counterpart';
    END IF;
END
$$;
-- +goose StatementEnd

UPDATE public.transition_history SET category = 'desired_state' WHERE category = 'request';

UPDATE public.transition_history SET category = 'state' WHERE category = 'lifecycle';

ALTER TABLE public.transition_history ADD CONSTRAINT ck_transition_history_category CHECK (category IN ('desired_state', 'state'));

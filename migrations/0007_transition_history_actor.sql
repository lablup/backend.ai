-- +goose Up

-- A change made with no principal (a worker) has actor_type 'worker' and no actor_id. A change made by a user has
-- both. The rows written before have a NULL actor_type for a worker.
UPDATE public.transition_history SET actor_type = 'worker' WHERE actor_type IS NULL;

ALTER TABLE public.transition_history ALTER COLUMN actor_type SET NOT NULL;

ALTER TABLE public.transition_history ADD CONSTRAINT ck_transition_history_actor_id CHECK ((actor_type = 'user') = (actor_id IS NOT NULL));

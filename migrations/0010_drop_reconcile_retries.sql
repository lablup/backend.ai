-- The retry count and the next attempt time of a target come from the failure row of the
-- transition record (BEP-1095), so the retry record of the reconcile layer is dropped.

-- +goose Up

DROP TABLE public.reconcile_retries;

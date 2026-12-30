-- BAI-3447: an image keeps the ENTRYPOINT and the CMD of its config. NULL is a value no scan has
-- read; an image that has none holds an empty array.

-- +goose Up

ALTER TABLE public.images ADD COLUMN entrypoint text[];
ALTER TABLE public.images ADD COLUMN cmd text[];

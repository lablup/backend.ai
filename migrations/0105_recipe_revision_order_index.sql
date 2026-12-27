-- +goose Up

CREATE INDEX ix_recipe_revisions_number ON public.recipe_revisions USING btree (number, id);

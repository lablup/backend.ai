-- BEP-1097: the indexes of the order fields of the data source search.

-- +goose Up

CREATE INDEX ix_data_sources_created_at ON public.data_sources USING btree (created_at, id);
CREATE INDEX ix_data_sources_updated_at ON public.data_sources USING btree (updated_at, id);

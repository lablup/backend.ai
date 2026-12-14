-- The enabled state an operator set for an entity extension (BEP-1096). The code registers the
-- entity extensions; this table keeps only the state. A name with no row is enabled, and a row
-- whose name is not registered is ignored.

-- +goose Up

CREATE TABLE public.entity_extensions (
    kind character varying(64) NOT NULL,
    name character varying(64) NOT NULL,
    enabled boolean NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT pk_entity_extensions PRIMARY KEY (kind, name)
);

-- BEP-1092: where the worker wrote the ext_authz settings of a Gateway and whether they are
-- applied. A row outlives its ingress and a change of the Gateway of the ingress, so that the
-- settings can be deleted. The component tokens are in ingress_component_tokens.

-- +goose Up

-- The settings of an ingress are applied only when the row of the Gateway the ingress has now
-- has that ingress_id and the state applied. A row of a Gateway it left may say the same.
-- token_hash is the SHA-256 of the component token of ingress_id the Gateway is to have, NULL
-- while none was issued for it. unused_since is when no authenticated ingress used the Gateway
-- any more.
CREATE TABLE public.ingress_gateway_auths (
    execution_environment_id uuid NOT NULL,
    gateway_namespace character varying(63) NOT NULL,
    gateway_name character varying(253) NOT NULL,
    ingress_id uuid,
    token_hash bytea,
    state character varying(16) DEFAULT 'pending' NOT NULL,
    failure_reason text,
    unused_since timestamp with time zone,
    changed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT pk_ingress_gateway_auths PRIMARY KEY (execution_environment_id, gateway_namespace, gateway_name),
    CONSTRAINT fk_ingress_gateway_auths_execution_environment_id_execution_environments FOREIGN KEY (execution_environment_id) REFERENCES public.execution_environments(id) ON DELETE CASCADE,
    CONSTRAINT fk_ingress_gateway_auths_ingress_id_ingresses FOREIGN KEY (ingress_id) REFERENCES public.ingresses(id) ON DELETE SET NULL,
    CONSTRAINT ck_ingress_gateway_auths_token_hash CHECK (pg_catalog.octet_length(token_hash) = 32),
    CONSTRAINT ck_ingress_gateway_auths_state CHECK (state IN ('pending', 'applied', 'failed')),
    CONSTRAINT ck_ingress_gateway_auths_applied CHECK (state <> 'applied' OR token_hash IS NOT NULL)
);

CREATE INDEX ix_ingress_gateway_auths_ingress_id ON public.ingress_gateway_auths USING btree (ingress_id);

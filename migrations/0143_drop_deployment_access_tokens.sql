-- BAI-3434: drops `deployment_access_tokens`. 0140 moved its tokens to access tokens of
-- ingresses; the ones it left out go with the table.
--
-- It stops when the table has a token written since 0140 applied that 0140 would have moved: not
-- expired, of a deployment with an ingress frontend that is not releasing, and no ingress access
-- token of its id. After 0140 only an old manager writes one. The message gives the count only.
--
-- The goose table keeps the time of 0140 without a zone, in that of the session that applied it.
-- It is read as UTC less 14 hours, the largest offset east of UTC, so no token written after 0140
-- is left out whatever the zones. A row written up to 26 hours before 0140 can stop the file too:
-- a moved token purged since, one of a dependency removed since, and one not moved whose
-- deployment has an ingress frontend since (migrations/docs/upgrade.md).
--
-- Stop the manager: an old one reads the table.

-- +goose Up

-- +goose StatementBegin
DO $$
DECLARE
    unmoved bigint;
    total bigint;
BEGIN
    SELECT pg_catalog.count(*) INTO unmoved
    FROM public.deployment_access_tokens AS t
    WHERE t.created_at > (
            SELECT v.tstamp AT TIME ZONE 'UTC' - interval '14 hours' FROM public.goose_db_version AS v
            WHERE v.version_id = 140 AND v.is_applied ORDER BY v.id DESC LIMIT 1)
        AND NOT EXISTS (SELECT 1 FROM public.ingress_access_tokens AS a WHERE a.id = t.id)
        AND (t.expires_at IS NULL OR t.expires_at > now())
        AND EXISTS (
            SELECT 1
            FROM public.ingress_backends AS b
            JOIN public.ingress_frontends AS f ON f.ingress_id = b.ingress_id
            WHERE b.entity_type = 'deployment' AND b.entity_id = t.deployment_id AND f.state <> 'releasing');
    IF unmoved > 0 THEN
        RAISE EXCEPTION '% access tokens of deployments written since 0140 are not moved to ingresses', unmoved;
    END IF;

    SELECT pg_catalog.count(*) INTO total FROM public.deployment_access_tokens;
    RAISE NOTICE 'dropped deployment_access_tokens with % rows', total;
END
$$;
-- +goose StatementEnd

DROP TABLE public.deployment_access_tokens;

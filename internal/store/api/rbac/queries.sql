-- name: SelectGrantedBits :many
-- node_type is the type a key is decided as: a deployment that a model deployment owns is the
-- model deployment of the same id (internal/store/KNOWLEDGE.md). The result keeps the type of the key.
WITH keys AS (
    SELECT t.entity_type, i.entity_id,
           CASE WHEN m.id IS NULL THEN t.entity_type ELSE 'model_deployment' END AS node_type,
           COALESCE(sqlc.narg(subject_type)::text, CASE WHEN m.id IS NULL THEN t.entity_type ELSE 'model_deployment' END) AS subject_type
    FROM unnest(@entity_types::text[]) WITH ORDINALITY AS t(entity_type, ord)
    JOIN unnest(@entity_ids::uuid[]) WITH ORDINALITY AS i(entity_id, ord) ON i.ord = t.ord
    LEFT JOIN model_deployments AS m ON t.entity_type = 'deployment' AND m.id = i.entity_id
)
SELECT k.entity_type::text AS entity_type, k.entity_id::uuid AS entity_id, 31::smallint AS granted
FROM keys AS k
JOIN virtual_entities AS n ON n.entity_type = k.node_type AND n.entity_id = k.entity_id
WHERE @superadmin::boolean
UNION ALL
SELECT k.entity_type::text AS entity_type, k.entity_id::uuid AS entity_id, bit_or(p.permission & COALESCE(sb.permission_cap, 31::smallint))::smallint AS granted
FROM keys AS k
JOIN virtual_entities AS n ON n.entity_type = k.node_type AND n.entity_id = k.entity_id
JOIN entity_memberships AS em ON em.member_entity_id = n.id
JOIN scope_bindings AS sb ON sb.virtual_entity_id = em.virtual_entity_id
JOIN virtual_entities AS g ON g.id = sb.scope_entity_id
JOIN roles AS r ON r.scope_type = g.entity_type AND r.scope_id = g.entity_id
JOIN permissions AS p ON p.role_id = r.id AND p.entity_type = k.subject_type AND p.all_fields
JOIN role_user_relations AS ur ON ur.role_id = r.id
LEFT JOIN entity_membership_caps AS c
    ON c.membership_id = em.id AND c.permission = p.permission AND c.all_fields
WHERE NOT @superadmin::boolean
  AND ur.user_id = @user_id
  AND r.state = 'ready'
  AND (
      NOT em.capped
      OR (
          c.id IS NOT NULL
          AND n.entity_type = k.subject_type
          AND sb.scope_entity_id = sb.virtual_entity_id
      )
  )
GROUP BY k.entity_type, k.entity_id;

-- name: SelectSingletonIDs :many
SELECT ge.name, ge.id::uuid AS id
FROM global_entities AS ge
JOIN virtual_entities AS n ON n.entity_type = 'global' AND n.entity_id = ge.id
WHERE ge.name IN ('global', 'public');

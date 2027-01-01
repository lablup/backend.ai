package migrate_test

import "testing"

// A ratio written before the step, with no frontend of the deployment waiting, is recorded applied
// at the later of its write and the last change of a frontend.
func TestMigration0137DeploymentTrafficAppliedAtMigration(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct{ state, want string }{
		"no frontend waits": {"applied", "frontend"},
		"a frontend waits":  {"pending", "none"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			db := openWithFrontends(t)
			mustUpThrough(t, db, frontendIngressStep)
			mustExec(t, db, `SET session_replication_role = replica`)
			mustExec(t, db, `INSERT INTO public.replica_groups (id, deployment_id, current_revision_id, session_group_id, state, state_changed_at, traffic_weight_changed_at)
				SELECT gen_random_uuid(), id, gen_random_uuid(), gen_random_uuid(), 'ready', now(), now() - interval '2 hours' FROM public.deployments`)
			mustExec(t, db, `SET session_replication_role = origin`)
			mustExec(t, db, `UPDATE public.ingress_frontends SET state = '`+c.state+`', changed_at = now() - interval '1 hour'`)

			mustUpThrough(t, db, "deployment_traffic_applied_at")

			wantText(t, db, c.want, `SELECT CASE WHEN d.traffic_applied_at IS NULL THEN 'none'
				WHEN d.traffic_applied_at = (SELECT max(changed_at) FROM public.ingress_frontends) THEN 'frontend'
				ELSE d.traffic_applied_at::text END FROM public.deployments d`)
		})
	}
}

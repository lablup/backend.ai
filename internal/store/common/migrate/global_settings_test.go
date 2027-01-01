package migrate_test

import "testing"

func TestMigration0155GlobalSettingsKeepOneRowInRange(t *testing.T) {
	t.Parallel()
	db := openThrough(t, "global_settings")
	ctx := t.Context()
	var days int
	if err := db.QueryRowContext(ctx, `SELECT max_access_token_lifetime_days FROM public.global_settings`).Scan(&days); err != nil {
		t.Fatal(err)
	}
	if days != 365 {
		t.Fatalf("days = %d, want 365", days)
	}
	for name, c := range map[string]struct {
		query string
		ok    bool
	}{
		"1":            {query: `UPDATE public.global_settings SET max_access_token_lifetime_days = 1`, ok: true},
		"3650":         {query: `UPDATE public.global_settings SET max_access_token_lifetime_days = 3650`, ok: true},
		"0":            {query: `UPDATE public.global_settings SET max_access_token_lifetime_days = 0`},
		"3651":         {query: `UPDATE public.global_settings SET max_access_token_lifetime_days = 3651`},
		"second row":   {query: `INSERT INTO public.global_settings (id) VALUES (true)`},
		"other row id": {query: `INSERT INTO public.global_settings (id) VALUES (false)`},
	} {
		if _, err := db.ExecContext(ctx, c.query); (err == nil) != c.ok {
			t.Errorf("%s: err = %v, want ok=%v", name, err, c.ok)
		}
	}
}

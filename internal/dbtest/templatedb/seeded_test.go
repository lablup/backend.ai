package templatedb

import (
	"testing"
	"testing/fstest"
)

func TestCheckSeeded(t *testing.T) {
	t.Parallel()
	one := fstest.MapFS{"0001_a.sql": {Data: []byte("a")}}
	two := fstest.MapFS{"0001_a.sql": {Data: []byte("a")}, "0002_b.sql": {Data: []byte("b")}}
	changed := fstest.MapFS{"0001_a.sql": {Data: []byte("x")}, "0002_b.sql": {Data: []byte("b")}}

	cases := map[string]struct {
		before  fstest.MapFS
		through fstest.MapFS
		nilBase bool
		wantErr bool
	}{
		"a prefix of through":               {before: one, through: two},
		"the same files":                    {before: two, through: two},
		"a file with another content":       {before: one, through: changed, wantErr: true},
		"a file that through does not have": {before: two, through: one, wantErr: true},
		"no before":                         {nilBase: true, through: two, wantErr: true},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var err error
			if c.nilBase {
				err = checkSeeded(nil, c.through)
			} else {
				err = checkSeeded(c.before, c.through)
			}
			if (err != nil) != c.wantErr {
				t.Errorf("checkSeeded error = %v, want error %v", err, c.wantErr)
			}
		})
	}
}

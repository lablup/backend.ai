package kernelentrypoint_test

import (
	"slices"
	"testing"
	"time"

	"github.com/lablup/backend.ai/internal/domain/kernelentrypoint"
)

func lookup(env map[string]string) func(string) (string, bool) {
	return func(name string) (string, bool) {
		value, ok := env[name]
		return value, ok
	}
}

// with adds the empty list of user names, which Parse requires.
func with(env map[string]string) map[string]string {
	env[kernelentrypoint.EnvUserEnvironNames] = ""
	return env
}

func TestParseIDs(t *testing.T) {
	for name, tc := range map[string]struct {
		env      map[string]string
		uid, gid uint32
		others   []uint32
		dataGID  uint32 // the group of the vfolders
	}{
		"none": {map[string]string{}, 1000, 1000, nil, 0},
		"root": {map[string]string{"BACKENDAI_UID": "0", "BACKENDAI_GID": "0", "BACKENDAI_ADDITIONAL_GIDS": "0"}, 1000, 1000, nil, 0},
		"given": {map[string]string{
			"BACKENDAI_UID": "1234", "BACKENDAI_GID": "2345", "BACKENDAI_ADDITIONAL_GIDS": "4567",
		}, 1234, 2345, []uint32{4567}, 0},
		"data gid": {map[string]string{
			"BACKENDAI_UID": "1234", "BACKENDAI_GID": "2345", "BACKENDAI_DATA_GID": "3456", "BACKENDAI_ADDITIONAL_GIDS": "3456,4567,4567,2345",
		}, 1234, 3456, []uint32{4567, 2345}, 3456},
	} {
		c, err := kernelentrypoint.Parse(lookup(with(tc.env)))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if c.UID != tc.uid || c.MainGID != tc.gid || !slices.Equal(c.SupplementaryGID, tc.others) || c.DataGID != tc.dataGID {
			t.Errorf("%s: uid %d, gid %d, groups %v, data gid %d", name, c.UID, c.MainGID, c.SupplementaryGID, c.DataGID)
		}
	}
}

func TestParseValues(t *testing.T) {
	c, err := kernelentrypoint.Parse(lookup(with(map[string]string{})))
	if err != nil || c.ReadinessPort != 2000 || c.BootstrapDir != "/etc/backend.ai/bootstrap" || c.UseSudo || c.StopTimeout != 10*time.Second {
		t.Fatalf("defaults: %+v, %v", c, err)
	}
	c, err = kernelentrypoint.Parse(lookup(map[string]string{
		"BACKENDAI_USER_ENVIRON_NAMES": "BASH_ENV,LD_PRELOAD",
		"BACKENDAI_STARTUP_COMMAND":    "echo $HOME",
		"BACKENDAI_APPS":               `[{"name":"jupyter","protocol":"http","ports":[8080]}]`,
		"BACKENDAI_MOUNTS":             `[{"path":"/home/work/data","kind":"vfolder"}]`,
		"BACKENDAI_PREOPEN_PORTS":      "8000,8001",
	}))
	if err != nil || !slices.Equal(c.UserEnvironNames, []string{"BASH_ENV", "LD_PRELOAD"}) ||
		c.StartupCommand != "echo $HOME" || len(c.Apps) != 1 || c.Apps[0].Ports[0] != 8080 || c.Mounts[0].Kind != kernelentrypoint.MountVFolder ||
		!slices.Equal(c.PreopenPorts, []uint16{8000, 8001}) {
		t.Errorf("values: %+v, %v", c, err)
	}
}

func TestParseRefuses(t *testing.T) {
	for name, env := range map[string]map[string]string{
		"no list of user names": {},
		"a contract name":       {"BACKENDAI_USER_ENVIRON_NAMES": "A,BACKENDAI_UID"},
		"a bad uid":             with(map[string]string{"BACKENDAI_UID": "-1"}),
		"a bad port":            with(map[string]string{"BACKENDAI_READINESS_PORT": "0"}),
		"a zero stop timeout":   with(map[string]string{"BACKENDAI_STOP_TIMEOUT": "0"}),
		"a bad preopen port":    with(map[string]string{"BACKENDAI_PREOPEN_PORTS": "8000,x"}),
		"bad apps":              with(map[string]string{"BACKENDAI_APPS": "x"}),
	} {
		if _, err := kernelentrypoint.Parse(lookup(env)); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

package session

import "testing"

func TestTheDevicesOfAnEndedKernelWithNoRecordAreUnknown(t *testing.T) {
	ran := KernelDeviceRecord{GPU: true, State: KernelTerminated, Started: true}
	for name, tc := range map[string]struct {
		change func(*KernelDeviceRecord)
		want   bool
	}{
		"started":            {func(*KernelDeviceRecord) {}, true},
		"exited, not seen":   {func(r *KernelDeviceRecord) { r.Started, r.Exited = false, true }, true},
		"never ran":          {func(r *KernelDeviceRecord) { r.Started = false }, false},
		"still running":      {func(r *KernelDeviceRecord) { r.State = KernelRunning }, false},
		"recorded":           {func(r *KernelDeviceRecord) { r.Recorded = true }, false},
		"no GPU asked":       {func(r *KernelDeviceRecord) { r.GPU = false }, false},
		"cancelled in queue": {func(r *KernelDeviceRecord) { r.State, r.Started = KernelCancelled, false }, false},
	} {
		r := ran
		tc.change(&r)
		if got := r.Unknown(); got != tc.want {
			t.Errorf("%s: unknown = %v, want %v", name, got, tc.want)
		}
	}
}

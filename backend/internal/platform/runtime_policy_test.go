package platform

import "testing"

func TestRuntimePolicyDefaultsAndSelfUseModeValidate(t *testing.T) {
	if err := validateRuntimePolicy(DefaultRuntimePolicy()); err != nil {
		t.Fatalf("default runtime policy error = %v", err)
	}
	t.Setenv("CANVAS_WORKER_CONCURRENCY", "")
	selfUse := SelfUseRuntimePolicy()
	if err := validateRuntimePolicy(selfUse); err != nil {
		t.Fatalf("self-use runtime policy error = %v", err)
	}
	if selfUse.Task.WorkerConcurrency != 4 || selfUse.Task.ActiveTaskLimit != 999 || selfUse.Task.ChannelConcurrency != 999 || selfUse.Resource.ResourceUploadMB != 2048 || selfUse.Resource.GeneratedFileMB != 2048 || selfUse.Request.SystemRelayResponseMB != 999 {
		t.Fatalf("self-use maxima = worker %d, upload %d, generated %d, relay %d", selfUse.Task.WorkerConcurrency, selfUse.Resource.ResourceUploadMB, selfUse.Resource.GeneratedFileMB, selfUse.Request.SystemRelayResponseMB)
	}
}

func TestRuntimePolicyRejectsSingleFileAboveAccountCapacity(t *testing.T) {
	policy := DefaultRuntimePolicy()
	policy.Resource.StoredFileGB = 1
	policy.Resource.ResourceUploadMB = 999
	if err := validateRuntimePolicy(policy); err != nil {
		t.Fatalf("999MB should fit in 1GB: %v", err)
	}
	policy.Resource.StoredFileGB = 0
	if err := validateRuntimePolicy(policy); err == nil {
		t.Fatal("zero account capacity should be rejected")
	}
}

func TestLocalModeWorkerConcurrencyReadsDynamicProviderImmediately(t *testing.T) {
	t.Setenv("CANVAS_WORKER_CONCURRENCY", "")
	svc := NewLocal(nil, nil, nil)
	current := 24
	svc.SetLocalWorkerConcurrencyProvider(func() int { return current })

	setting, err := svc.RuntimeConcurrencySetting()
	if err != nil || setting.WorkerConcurrency != 24 {
		t.Fatalf("initial concurrency = %d err=%v, want 24", setting.WorkerConcurrency, err)
	}
	current = 50
	setting, err = svc.RuntimeConcurrencySetting()
	if err != nil || setting.WorkerConcurrency != 50 {
		t.Fatalf("updated concurrency = %d err=%v, want 50", setting.WorkerConcurrency, err)
	}
	policy, err := svc.RuntimePolicy()
	if err != nil || policy.Task.WorkerConcurrency != 50 {
		t.Fatalf("updated policy concurrency = %d err=%v, want 50", policy.Task.WorkerConcurrency, err)
	}

	// Explicit environment override still takes precedence over workspace preference.
	t.Setenv("CANVAS_WORKER_CONCURRENCY", "12")
	setting, err = svc.RuntimeConcurrencySetting()
	if err != nil || setting.WorkerConcurrency != 12 {
		t.Fatalf("env override concurrency = %d err=%v, want 12", setting.WorkerConcurrency, err)
	}
}

package service_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"go.uber.org/zap"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"alphahunter/core"
	"alphahunter/jobs"
	"alphahunter/model"
	"alphahunter/service"
)

// setupSchedulerTestDB builds an in-memory SQLite DB with the
// scheduler_jobs table migrated. Used by every test in this file.
//
// Uses a unique DSN per call so the tests don't share the
// default "file::memory:?cache=shared" cache (otherwise rows
// from earlier tests leak into later ones).
func setupSchedulerTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := "file:sche_test_" + t.Name() + "?mode=memory&cache=private"
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(&model.SchedulerJob{}); err != nil {
		t.Fatalf("automigrate scheduler_jobs: %v", err)
	}
	return db
}

// stubResolver is a JobResolver we control. Returns ok=false for
// unknown names (mirrors jobs.ResolveJobFunc behavior) so the
// service's "reject unknown name" path is exercised.
func stubResolver() service.JobResolver {
	return func(name string) (func(), bool) {
		if !jobs.KnownJobName(name) {
			return nil, false
		}
		return func() {}, true
	}
}

// TestSchedulerConfigService_Create_RejectsUnknownName — Create
// must refuse names the dispatcher doesn't know. The point of
// the API isn't to add brand-new job types; only to CRUD the
// predefined ones.
func TestSchedulerConfigService_Create_RejectsUnknownName(t *testing.T) {
	db := setupSchedulerTestDB(t)
	svc := service.NewSchedulerConfigService(db, nil, stubResolver(), zap.NewNop())

	_, err := svc.Create(context.Background(), service.CreateJobRequest{
		Name: "totally-bogus-job",
		Spec: "0 0 * * * *",
	})
	if err == nil {
		t.Fatal("expected error for unknown name, got nil")
	}
	if !errors.Is(err, service.ErrBadRequest) {
		t.Errorf("expected ErrBadRequest, got %v", err)
	}
}

// TestSchedulerConfigService_Create_RejectsBadSpec — non-cron
// strings must be rejected before the DB write.
func TestSchedulerConfigService_Create_RejectsBadSpec(t *testing.T) {
	db := setupSchedulerTestDB(t)
	svc := service.NewSchedulerConfigService(db, nil, stubResolver(), zap.NewNop())

	for _, bad := range []string{"", "not a cron", "60 0 * * * *", "* *"} {
		_, err := svc.Create(context.Background(), service.CreateJobRequest{
			Name: "stock_list_sync",
			Spec: bad,
		})
		if err == nil {
			t.Errorf("expected error for spec=%q, got nil", bad)
			continue
		}
		if !errors.Is(err, service.ErrBadRequest) {
			t.Errorf("spec=%q: expected ErrBadRequest, got %v", bad, err)
		}
	}
}

// TestSchedulerConfigService_Create_AcceptsKnownName — happy
// path: known name + valid 6-field spec → row inserted, returns
// the DTO. Verifies the basic CRUD flow.
func TestSchedulerConfigService_Create_AcceptsKnownName(t *testing.T) {
	db := setupSchedulerTestDB(t)
	svc := service.NewSchedulerConfigService(db, nil, stubResolver(), zap.NewNop())

	dto, err := svc.Create(context.Background(), service.CreateJobRequest{
		Name:        "stock_list_sync",
		Spec:        "0 0 9 * * 1-5",
		Description: "test job",
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if dto.Name != "stock_list_sync" {
		t.Errorf("name = %q, want stock_list_sync", dto.Name)
	}
	if dto.Spec != "0 0 9 * * 1-5" {
		t.Errorf("spec = %q", dto.Spec)
	}

	// List should now contain exactly one row.
	rows, err := svc.List(context.Background())
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(rows) != 1 {
		t.Errorf("len(rows) = %d, want 1", len(rows))
	}
}

// TestSchedulerConfigService_Create_DuplicateName — second Create
// for the same name must fail (unique index on name). We don't
// strictly require ErrConflict — the service's Wrap() preserves
// the underlying driver error, which on SQLite is the
// "UNIQUE constraint failed" string. The test just asserts it's
// a non-nil error mentioning the conflict.
func TestSchedulerConfigService_Create_DuplicateName(t *testing.T) {
	db := setupSchedulerTestDB(t)
	svc := service.NewSchedulerConfigService(db, nil, stubResolver(), zap.NewNop())

	_, err := svc.Create(context.Background(), service.CreateJobRequest{
		Name: "kline_sync",
		Spec: "0 30 16 * * *",
	})
	if err != nil {
		t.Fatalf("first Create: %v", err)
	}

	_, err = svc.Create(context.Background(), service.CreateJobRequest{
		Name: "kline_sync",
		Spec: "0 0 12 * * *",
	})
	if err == nil {
		t.Fatal("expected error on duplicate name, got nil")
	}
	// SQLite surfaces the constraint violation via the error message
	// — check for the canonical "UNIQUE constraint failed" prefix.
	if !strings.Contains(err.Error(), "UNIQUE constraint failed") &&
		!strings.Contains(err.Error(), "Duplicate") {
		t.Errorf("expected unique-violation error, got: %v", err)
	}
}

// TestSchedulerConfigService_Update_Reregisters — Update with a
// new spec must re-register the job in the live cron so behavior
// tracks the DB immediately. We use a real core.Scheduler and
// verify the entry exists under the new spec.
func TestSchedulerConfigService_Update_Reregisters(t *testing.T) {
	db := setupSchedulerTestDB(t)
	sch := core.NewScheduler(time.UTC, zap.NewNop())
	svc := service.NewSchedulerConfigService(db, sch, stubResolver(), zap.NewNop())

	_, err := svc.Create(context.Background(), service.CreateJobRequest{
		Name: "quote_sync",
		Spec: "0 * 9-15 * * 1-5",
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if !sch.HasJob("quote_sync") {
		t.Fatal("expected job to be registered after Create")
	}

	// Bump to a different spec; service should Unregister + Register
	// under the same name. After Update, HasJob stays true. The
	// test's main assertion is "no error + entry still exists";
	// a malformed spec would have failed at Register and surfaced
	// as the Update error.
	_, err = svc.Update(context.Background(), "quote_sync", service.UpdateJobRequest{
		Spec: stringPtr("0 */5 9-15 * * 1-5"),
	})
	if err != nil {
		t.Fatalf("Update: %v", err)
	}
	if !sch.HasJob("quote_sync") {
		t.Fatal("expected job to remain registered after Update")
	}
	entry := sch.Entry("quote_sync")
	if entry == nil {
		t.Fatal("expected entry after Update")
	}
	// Note: NextRun is zero until the cron is started (robfig/cron
	// lazy-initializes Next on Start). We don't call Start in this
	// test — the registration itself is what we care about.
}

// TestSchedulerConfigService_Update_ToggleEnabled — flipping
// enabled=true → false must unregister the live job; toggling
// back must re-register.
func TestSchedulerConfigService_Update_ToggleEnabled(t *testing.T) {
	db := setupSchedulerTestDB(t)
	sch := core.NewScheduler(time.UTC, zap.NewNop())
	svc := service.NewSchedulerConfigService(db, sch, stubResolver(), zap.NewNop())

	_, err := svc.Create(context.Background(), service.CreateJobRequest{
		Name: "index_list_sync",
		Spec: "0 30 0 * * 1",
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if !sch.HasJob("index_list_sync") {
		t.Fatal("expected registered after Create")
	}

	// Disable.
	_, err = svc.Update(context.Background(), "index_list_sync", service.UpdateJobRequest{
		Enabled: boolPtr(false),
	})
	if err != nil {
		t.Fatalf("Update disable: %v", err)
	}
	if sch.HasJob("index_list_sync") {
		t.Error("expected unregistered after enabled=false")
	}

	// Re-enable.
	_, err = svc.Update(context.Background(), "index_list_sync", service.UpdateJobRequest{
		Enabled: boolPtr(true),
	})
	if err != nil {
		t.Fatalf("Update enable: %v", err)
	}
	if !sch.HasJob("index_list_sync") {
		t.Error("expected re-registered after enabled=true")
	}
}

// TestSchedulerConfigService_Delete_Unregisters — Delete must
// remove the row AND unregister from the live cron.
func TestSchedulerConfigService_Delete_Unregisters(t *testing.T) {
	db := setupSchedulerTestDB(t)
	sch := core.NewScheduler(time.UTC, zap.NewNop())
	svc := service.NewSchedulerConfigService(db, sch, stubResolver(), zap.NewNop())

	_, err := svc.Create(context.Background(), service.CreateJobRequest{
		Name: "industry_sync",
		Spec: "0 0 1 * * 1",
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if !sch.HasJob("industry_sync") {
		t.Fatal("expected registered after Create")
	}

	if err := svc.Delete(context.Background(), "industry_sync"); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if sch.HasJob("industry_sync") {
		t.Error("expected unregistered after Delete")
	}
	// Second delete → ErrNotFound.
	err = svc.Delete(context.Background(), "industry_sync")
	if !errors.Is(err, service.ErrNotFound) {
		t.Errorf("expected ErrNotFound on second Delete, got %v", err)
	}
}

// TestSchedulerConfigService_NoScheduler_DBWritesStillWork —
// when sch=nil the service must still persist CRUD; only the
// live re-registration is a no-op. This is the graceful
// degradation path used when config.scheduler.enabled=false.
func TestSchedulerConfigService_NoScheduler_DBWritesStillWork(t *testing.T) {
	db := setupSchedulerTestDB(t)
	// sch = nil, resolver = nil.
	svc := service.NewSchedulerConfigService(db, nil, nil, zap.NewNop())

	// Create succeeds (no resolver → unknown-name check skipped).
	dto, err := svc.Create(context.Background(), service.CreateJobRequest{
		Name: "stock_list_sync",
		Spec: "0 0 9 * * 1-5",
	})
	if err != nil {
		t.Fatalf("Create with nil sch: %v", err)
	}
	if dto.Name != "stock_list_sync" {
		t.Errorf("name = %q", dto.Name)
	}

	// Update succeeds.
	_, err = svc.Update(context.Background(), "stock_list_sync", service.UpdateJobRequest{
		Spec: stringPtr("0 0 10 * * 1-5"),
	})
	if err != nil {
		t.Fatalf("Update with nil sch: %v", err)
	}

	// Delete succeeds.
	if err := svc.Delete(context.Background(), "stock_list_sync"); err != nil {
		t.Fatalf("Delete with nil sch: %v", err)
	}
}

// TestSchedulerConfigService_Get_NotFound — Get on a missing
// name returns ErrNotFound.
func TestSchedulerConfigService_Get_NotFound(t *testing.T) {
	db := setupSchedulerTestDB(t)
	svc := service.NewSchedulerConfigService(db, nil, nil, zap.NewNop())

	_, err := svc.Get(context.Background(), "nope")
	if !errors.Is(err, service.ErrNotFound) {
		t.Errorf("expected ErrNotFound, got %v", err)
	}
}

// TestValidateCronSpec — table-driven, covers the common valid
// patterns + the common rejection modes the seed/admin paths
// rely on.
func TestValidateCronSpec(t *testing.T) {
	cases := []struct {
		spec   string
		valid  bool
		remark string
	}{
		// valid
		{"0 */5 * * * *", true, "every 5 min, sec=0"},
		{"30 0 9 * * 1-5", true, "9:00:30 weekdays"},
		{"0 0 0 * * 0", true, "midnight Sunday"},
		{"15 14 1 * * *", true, "14:01:15 daily"},
		// invalid
		{"", false, "empty"},
		{"not a cron", false, "gibberish"},
		{"60 0 * * * *", false, "sec=60 out of range"},
		{"* *", false, "too few fields"},
		{"* * * * * * *", false, "too many fields"},
	}
	for _, c := range cases {
		err := service.ValidateCronSpec(c.spec)
		got := err == nil
		if got != c.valid {
			t.Errorf("ValidateCronSpec(%q) valid=%v want=%v err=%v (%s)",
				c.spec, got, c.valid, err, c.remark)
		}
	}
}

// --- helpers ---

func stringPtr(s string) *string { return &s }
func boolPtr(b bool) *bool       { return &b }
